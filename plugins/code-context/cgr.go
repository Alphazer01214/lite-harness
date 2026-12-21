package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// Use the versioned SQLite export. The human-readable CLI/MCP output is
// budgeted, can omit arbitrary ranges, and is not a complete symbol graph.
func analyzeCGR(ctx context.Context, root, binary string) (*snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(binary) {
		return nil, errors.New("请配置 cgr 可执行文件的绝对路径")
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	workspace, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer workspace.Close()
	manifest, err := localCGRManifest(workspace)
	if err != nil {
		return nil, err
	}
	sqlite, err := exec.LookPath("sqlite3")
	if err != nil {
		return nil, errors.New("CodeGraph 导出需要 PATH 中有支持 -json 的 sqlite3")
	}
	tmp, err := os.MkdirTemp("", "lite-code-context-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	db := filepath.Join(tmp, "snapshot.db")
	cmd := exec.CommandContext(ctx, binary, "--path", root, "--no-sync", "export", "--sqlite", db)
	cmd.Dir = tmp
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("cgr 导出失败，请检查索引和 SQLite 导出支持：%w", err)
	}
	q := cgrDB{ctx: ctx, sqlite: sqlite, db: db}
	var meta []struct{ Version, Root string }
	if err := q.query("SELECT (SELECT value FROM meta WHERE key='schema_version') AS version, (SELECT value FROM meta WHERE key='project_root') AS root", &meta); err != nil {
		return nil, err
	}
	if len(meta) != 1 || meta[0].Version != "1" || !cgrSameRoot(root, meta[0].Root) {
		return nil, errors.New("CodeGraph 索引根目录或导出版本与当前工作区不匹配")
	}
	return q.snapshot(workspace, manifest)
}

// syncCGRIndex prepares the workspace's local CodeGraph index for an explicit
// user analyze request. Missing or invalid local indexes are built from
// scratch; otherwise the index is updated incrementally. Ordinary snapshot and
// tool queries never call this function.
func syncCGRIndex(ctx context.Context, root, binary string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !filepath.IsAbs(binary) {
		return errors.New("请配置 cgr 可执行文件的绝对路径")
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	workspace, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	action := "init"
	if _, manifestErr := localCGRManifest(workspace); manifestErr == nil {
		action = "sync"
	}
	if err := workspace.Close(); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, binary, action, root)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	message := strings.TrimSpace(string(out))
	if message != "" {
		message = "：" + clip(message, 300)
	}
	return fmt.Errorf("cgr %s 失败：%v%s", action, err, message)
}

func cgrSameRoot(a, b string) bool {
	if runtime.GOOS != "windows" {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	// Rust's canonicalize uses verbatim Windows paths, including UNC.
	normalize := func(s string) string {
		s = filepath.Clean(s)
		if strings.HasPrefix(s, "\\\\?\\UNC\\") {
			return "\\\\" + s[8:]
		}
		return strings.TrimPrefix(s, "\\\\?\\")
	}
	return strings.EqualFold(normalize(a), normalize(b))
}

// Store::locate walks ancestors. Require this directory's own manifest and
// ordinary local segments before calling cgr, even for a nested workspace.
func localCGRManifest(root *os.Root) (os.FileInfo, error) {
	const name = ".cgr/manifest"
	if dir, err := root.Lstat(".cgr"); err != nil || !dir.IsDir() {
		return nil, errors.New("工作区根目录没有本地 .cgr/ 索引")
	}
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 65536 {
		return nil, errors.New("工作区根目录缺少有效的 .cgr/manifest")
	}
	raw, err := root.ReadFile(name)
	if err != nil {
		return nil, err
	}
	var m struct {
		Base, Delta               string
		N_files, N_nodes, N_edges int
	}
	if json.Unmarshal(raw, &m) != nil || m.Base == "" {
		return nil, errors.New("CodeGraph manifest 格式无效")
	}
	if m.N_files > 4096 || m.N_nodes > 100000 || m.N_edges > 500000 {
		return nil, errors.New("CodeGraph 索引过大，请选择较小的工作区")
	}
	if locks, err := root.Lstat(".cgr/locks"); err == nil && !locks.IsDir() {
		return nil, errors.New("CodeGraph 锁目录无效")
	}
	for _, s := range []string{m.Base, m.Delta} {
		if s == "" {
			continue
		}
		if !filepath.IsLocal(s) || filepath.Base(s) != s || strings.ContainsAny(s, "\\:") || !strings.HasSuffix(s, ".seg") {
			return nil, errors.New("CodeGraph 索引分段路径无效")
		}
		fi, err := root.Lstat(".cgr/" + s)
		if err != nil || !fi.Mode().IsRegular() {
			return nil, errors.New("CodeGraph 索引分段缺失或无效")
		}
		if lock, err := root.Lstat(".cgr/locks/" + s + ".lock"); err == nil && !lock.Mode().IsRegular() {
			return nil, errors.New("CodeGraph 锁文件无效")
		}
	}
	return info, nil
}

type cgrDB struct {
	ctx        context.Context
	sqlite, db string
}

type cgrOutput struct{ data bytes.Buffer }

func (w *cgrOutput) Write(p []byte) (int, error) {
	if w.data.Len()+len(p) > 16<<20 {
		return 0, io.ErrShortBuffer
	}
	return w.data.Write(p)
}

func (q cgrDB) query(sql string, out any) error {
	// Do not load a user's .sqliterc or interpolate names from the workspace.
	cmd := exec.CommandContext(q.ctx, q.sqlite, "-init", os.DevNull, "-batch", "-readonly", "-json", q.db, sql)
	cmd.Dir = filepath.Dir(q.db)
	var data cgrOutput
	cmd.Stdout = &data
	if err := cmd.Run(); err != nil {
		if q.ctx.Err() != nil {
			return q.ctx.Err()
		}
		return fmt.Errorf("读取 CodeGraph SQLite 快照失败，请检查数据规模和 sqlite3 的 -json 支持：%w", err)
	}
	if data.data.Len() == 0 {
		return nil
	}
	if err := json.Unmarshal(data.data.Bytes(), out); err != nil {
		return fmt.Errorf("读取 CodeGraph JSON 失败：%w", err)
	}
	return nil
}

type cgrNode struct {
	ID, FileID, Line, End           int
	Parent                          *int
	Kind, Name, Qualified, Sig, Doc string
}

var cgrKinds = map[string]string{
	"class": "struct", "struct": "struct", "interface": "interface", "trait": "interface", "protocol": "interface",
	"enum": "type", "type_alias": "type", "union": "type", "method": "method", "function": "func", "component": "func", "route": "func",
}

func (q cgrDB) snapshot(root *os.Root, manifest os.FileInfo) (*snapshot, error) {
	var rows []struct {
		ID, Lines      int
		Path, Language string
		Size           int64
	}
	// CodeGraph schema v1 marks generated files with bit 2 and tests with bit 4.
	if err := q.query("SELECT f.id,f.path,f.language,f.size,max(n.end_line) AS lines FROM files f JOIN nodes n ON n.file_id=f.id WHERE (f.flags & 6)=0 GROUP BY f.id ORDER BY f.path LIMIT 4097", &rows); err != nil {
		return nil, err
	}
	if len(rows) > 4096 {
		return nil, errors.New("CodeGraph 文件数超过 4096")
	}
	out := &snapshot{Name: filepath.Base(root.Name()), Packages: []pkg{}, sources: map[string]string{}}
	files := map[int]*file{}
	skipped := 0
	for _, row := range rows {
		if err := q.ctx.Err(); err != nil {
			return nil, err
		}
		if !fs.ValidPath(row.Path) || !filepath.IsLocal(row.Path) || strings.ContainsAny(row.Path, "\\:") || skipDir(row.Path) {
			continue
		}
		fi, err := root.Lstat(row.Path)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() != row.Size || fi.ModTime().After(manifest.ModTime()) {
			skipped++
			continue
		}
		out.sources[row.Path] = cgrSourceID(fi)
		files[row.ID] = &file{ID: row.Path, Name: path.Base(row.Path), Language: row.Language, Lines: max(1, row.Lines), Symbols: []symbol{}, Imports: []string{}, External: []string{}}
	}
	if skipped != 0 {
		out.Warnings = append(out.Warnings, fmt.Sprintf("已跳过 %d 个缺失或可能已变更的文件，请点击「分析」或运行 cgr sync 更新 CodeGraph 索引后刷新。", skipped))
	}
	if err := q.symbols(files); err != nil {
		return nil, err
	}
	var imports []struct {
		FileID int
		Target *int
		Spec   string
	}
	if err := q.query("SELECT DISTINCT file_id AS fileid,target_file AS target,substr(spec,1,512) AS spec FROM imports LIMIT 100001", &imports); err != nil {
		return nil, err
	}
	if len(imports) > 100000 {
		return nil, errors.New("CodeGraph 导入记录过多")
	}
	for _, i := range imports {
		if f := files[i.FileID]; f != nil {
			if i.Target == nil {
				f.External = addUnique(f.External, i.Spec)
			} else if dst := files[*i.Target]; dst != nil && dst.ID != f.ID {
				f.FileImports = addUnique(f.FileImports, dst.ID)
				if dir := path.Dir(dst.ID); dir != path.Dir(f.ID) {
					f.Imports = addUnique(f.Imports, dir)
				}
			}
		}
	}
	dirs := map[string]int{}
	for _, row := range rows {
		f := files[row.ID]
		if f == nil {
			continue
		}
		dir := path.Dir(f.ID)
		if _, ok := dirs[dir]; !ok {
			dirs[dir] = len(out.Packages)
			name := path.Base(dir)
			if dir == "." {
				name = out.Name
			}
			out.Packages = append(out.Packages, pkg{ID: dir, Name: name})
		}
		p := &out.Packages[dirs[dir]]
		p.Files = append(p.Files, *f)
		p.Lines += f.Lines
	}
	return out, q.ctx.Err()
}

type cgrTypeRef struct {
	sym       *symbol
	pkg       string
	qualified string
	name      string
}

func isCGRTypeKind(kind string) bool {
	return kind == "struct" || kind == "interface" || kind == "type"
}

// stripTypeArgs removes generic/template arguments before comparing owners,
// e.g. Foo<Bar>::method and ns::Foo<T> resolve to the same owner path.
func stripTypeArgs(s string) string {
	if !strings.ContainsAny(s, "<>") {
		return s
	}
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch r {
		case '<':
			depth++
		case '>':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// splitOwnerQualified extracts the owner path and base type name from a
// qualified declaration such as "Interpreter::init_builtins",
// "ns::Box<T>::get" or "Auth.login". It returns empty values for free
// functions whose qualified name has no owner separator.
func splitOwnerQualified(qualified string) (string, string) {
	q := strings.TrimSpace(stripTypeArgs(qualified))
	idx, sepLen := -1, 0
	for _, sep := range []string{"::", ".", "#"} {
		if i := strings.LastIndex(q, sep); i > idx {
			idx, sepLen = i, len(sep)
		}
	}
	if idx <= 0 || sepLen == 0 {
		return "", ""
	}
	ownerPath := strings.TrimSpace(q[:idx])
	if ownerPath == "" {
		return "", ""
	}
	ownerName := ownerPath
	for _, sep := range []string{"::", ".", "#"} {
		if i := strings.LastIndex(ownerName, sep); i >= 0 && i+len(sep) < len(ownerName) {
			ownerName = ownerName[i+len(sep):]
		}
	}
	return ownerPath, strings.TrimSpace(ownerName)
}

func (q cgrDB) symbols(files map[int]*file) error {
	var rows []cgrNode
	if err := q.query("SELECT id,file_id AS fileid,kind,substr(name,1,240) AS name,substr(qualified_name,1,360) AS qualified,start_line AS line,end_line AS end,parent_id AS parent,substr(signature,1,512) AS sig,substr(docstring,1,180) AS doc FROM nodes WHERE kind NOT IN ('file','module','namespace','import','export','parameter','variable','constant') ORDER BY file_id,start_line,id LIMIT 40001", &rows); err != nil {
		return err
	}
	if len(rows) > 40000 {
		return errors.New("CodeGraph 声明数量过多")
	}
	nodes := map[int]*symbol{}
	ids := map[string]int{}
	var typeRefs []cgrTypeRef
	for _, n := range rows {
		f := files[n.FileID]
		kind := cgrKinds[n.Kind]
		if f == nil || kind == "" {
			continue
		}
		if len(nodes) >= 20000 {
			return errors.New("CodeGraph 符号数超过 20000")
		}
		// Numeric node IDs are local to an index generation. Retain stable
		// file-qualified identities across refreshes and distinguish overloads.
		key := f.ID + "#" + n.Qualified
		ids[key]++
		if ids[key] > 1 {
			key += ":" + strconv.Itoa(ids[key])
		}
		sig := n.Sig
		if strings.HasPrefix(sig, "(") {
			sig = n.Name + sig
		} else if sig == "" {
			sig = n.Kind + " " + n.Name
		}
		line := max(1, n.Line)
		sym := &symbol{ID: key, Kind: kind, Name: n.Name, Line: line, End: max(line, n.End), Sig: sig, Doc: n.Doc, Calls: []string{}}
		nodes[n.ID] = sym
		if isCGRTypeKind(kind) {
			qualified := stripTypeArgs(n.Qualified)
			if qualified == "" {
				qualified = n.Name
			}
			typeRefs = append(typeRefs, cgrTypeRef{sym: sym, pkg: path.Dir(f.ID), qualified: qualified, name: n.Name})
		}
	}
	resolveOwner := func(pkg, ownerPath, ownerName string) *symbol {
		lookup := func(match func(*cgrTypeRef) bool) (*symbol, bool) {
			var found *symbol
			seen := false
			for i := range typeRefs {
				ref := &typeRefs[i]
				if !match(ref) {
					continue
				}
				if !seen {
					seen, found = true, ref.sym
				} else if found.ID != ref.sym.ID {
					found = nil
				}
			}
			return found, seen
		}
		if ownerPath != "" {
			if gr, ok := lookup(func(r *cgrTypeRef) bool { return r.pkg == pkg && r.qualified == ownerPath }); ok {
				return gr
			}
			if gr, ok := lookup(func(r *cgrTypeRef) bool { return r.qualified == ownerPath }); ok {
				return gr
			}
		}
		if ownerName == "" {
			return nil
		}
		if gr, ok := lookup(func(r *cgrTypeRef) bool { return r.pkg == pkg && r.name == ownerName }); ok {
			return gr
		}
		if gr, ok := lookup(func(r *cgrTypeRef) bool { return r.name == ownerName }); ok {
			return gr
		}
		return nil
	}
	for _, n := range rows {
		f := files[n.FileID]
		if f == nil {
			continue
		}
		var owner *symbol
		if n.Parent != nil {
			owner = nodes[*n.Parent]
		}
		if owner != nil && isCGRTypeKind(owner.Kind) {
			switch n.Kind {
			case "field", "property", "enum_member":
				field := n.Sig
				if field == "" {
					field = n.Name
				}
				owner.Fields = append(owner.Fields, field)
			case "method":
				if s := nodes[n.ID]; s != nil {
					s.Recv, s.ReceiverID = owner.Name, owner.ID
				}
			}
			continue
		}
		if n.Kind != "method" {
			continue
		}
		s := nodes[n.ID]
		if s == nil {
			continue
		}
		// Out-of-line definitions (for example C++ methods defined in a .cpp
		// file while the class lives in a header) have the file as parent_id;
		// recover the owning type from qualified_name.
		ownerPath, ownerName := splitOwnerQualified(n.Qualified)
		if ownerPath == "" && ownerName == "" {
			continue
		}
		if resolved := resolveOwner(path.Dir(f.ID), ownerPath, ownerName); resolved != nil {
			s.Recv, s.ReceiverID = resolved.Name, resolved.ID
		}
	}
	var edges []struct {
		Source, Target int
		Kind           string
	}
	if err := q.query("SELECT DISTINCT source,target,kind FROM edges WHERE kind NOT IN ('contains','imports','exports') LIMIT 100001", &edges); err != nil {
		return err
	}
	if len(edges) > 100000 {
		return errors.New("CodeGraph 关联数量过多")
	}
	for _, e := range edges {
		src, dst := nodes[e.Source], nodes[e.Target]
		if src == nil || dst == nil || src == dst {
			continue
		}
		if e.Kind == "calls" {
			src.Calls = append(src.Calls, dst.ID)
		} else if !slices.Contains(src.Refs, dst.ID) {
			src.Refs = append(src.Refs, dst.ID)
		}
	}
	for _, n := range rows {
		if s := nodes[n.ID]; s != nil {
			f := files[n.FileID]
			f.Symbols = append(f.Symbols, *s)
		}
	}
	return nil
}
