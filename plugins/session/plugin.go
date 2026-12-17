package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

// defaultDir 相对插件进程的 CWD（Host 保证是插件目录）。
const defaultDir = "sessions"

type plugin struct {
	mu      sync.Mutex
	sdk     *pluginsdk.Plugin
	changes *changePublisher
	dir     string
	// reg 已打开文件句柄的 session（选中 workspace 的会话，或被按 id 访问的会话）
	reg map[string]*store
	// index 所有 session 的首行 meta，用于按 workspace 分类与懒加载
	index map[string]Meta
	// workspaces 持久化的 workspace 注册表
	workspaces *workspaceStore
}

func newPlugin() *plugin {
	return newPluginAtDir(defaultDir)
}

func newPluginAtDir(dir string) *plugin {
	if dir == "" {
		dir = defaultDir
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		panic(err)
	}
	workspaces, err := newWorkspaceStore(filepath.Join(dir, "workspaces.json"))
	if err != nil {
		panic(err)
	}
	p := &plugin{
		sdk:        pluginsdk.NewPlugin("session"),
		dir:        dir,
		reg:        make(map[string]*store),
		index:      make(map[string]Meta),
		workspaces: workspaces,
	}
	p.scanIndex()
	if selected, ok := workspaces.current(); ok {
		p.loadWorkspace(selected.Path)
	}
	return p
}

func (p *plugin) sessionPath(id string) string {
	return filepath.Join(p.dir, id+".jsonl")
}

// scanIndex 只读每个会话文件的首行 meta，建立 workspace 分类索引；
// 不打开文件句柄，也不解析 facts。旧会话按路径登记 workspace（仅内存）。
func (p *plugin) scanIndex() {
	ents, err := os.ReadDir(p.dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "session: read dir %s: %v\n", p.dir, err)
		return
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".jsonl")
		if id == "" {
			continue
		}
		meta, err := readFirstMeta(p.sessionPath(id))
		if err != nil {
			fmt.Fprintf(os.Stderr, "session: index %s: %v\n", id, err)
			continue
		}
		if meta.SessionId == "" {
			meta.SessionId = id
		}
		if strings.TrimSpace(meta.Workspace) != "" {
			meta = p.normalizeWorkspace(meta)
		}
		p.index[id] = meta
	}
}

// normalizeWorkspace 按路径把会话登记进 workspace 注册表并规范化 path（仅内存）。
func (p *plugin) normalizeWorkspace(meta Meta) Meta {
	record, _, err := p.workspaces.ensure(meta.Workspace, "", false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "session: bind workspace for %s: %v\n", meta.SessionId, err)
		return meta
	}
	meta.Workspace = record.Path
	return meta
}

// readFirstMeta 只读取 JSONL 的首行 meta。
func readFirstMeta(path string) (Meta, error) {
	f, err := os.Open(path)
	if err != nil {
		return Meta{}, err
	}
	defer f.Close()

	reader := bufio.NewReader(f)
	for {
		line, err := reader.ReadBytes('\n')
		if trimmed := strings.TrimSpace(string(line)); trimmed != "" {
			return decodeMeta(trimmed)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return Meta{}, fmt.Errorf("no meta record")
			}
			return Meta{}, err
		}
	}
}

// loadWorkspace 打开该 workspace 下尚未加载的会话文件。
// 调用方可能正持有 store。只释放空闲句柄，索引留在内存中。
func (p *plugin) loadWorkspace(workspacePath string) {
	if workspacePath == "" {
		return
	}
	key := workspacePathKey(workspacePath)
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, meta := range p.index {
		if workspacePathKey(meta.Workspace) != key || p.reg[id] != nil {
			continue
		}
		st, err := openStore(p.sessionPath(id), id)
		if err != nil {
			fmt.Fprintf(os.Stderr, "session: load %s: %v\n", id, err)
			continue
		}
		st.releaseFile()
		p.reg[id] = st
		current := st.snapshot().Meta
		p.index[id] = current
	}
}

// get 按需打开会话文件；会话可以不属于当前选中的 workspace。
func (p *plugin) get(id string) (*store, error) {
	if strings.TrimSpace(id) == "" {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "session_id is required")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if st := p.reg[id]; st != nil {
		return st, nil
	}
	if _, ok := p.index[id]; !ok {
		return nil, errSessionNotFound(id)
	}
	st, err := openStore(p.sessionPath(id), id)
	if err != nil {
		return nil, errHandler(err)
	}
	st.releaseFile()
	p.reg[id] = st
	current := st.snapshot().Meta
	p.index[id] = current
	return st, nil
}

func (p *plugin) close() {
	p.mu.Lock()
	stores := make([]*store, 0, len(p.reg))
	for _, st := range p.reg {
		stores = append(stores, st)
	}
	p.reg = make(map[string]*store)
	p.mu.Unlock()
	for _, st := range stores {
		st.close()
	}
}
