package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

const (
	maxSourceFileBytes = 2 << 20
	maxSourceLines     = 800
	maxSourceBytes     = 256 << 10
	defaultSourceLines = 400
)

type sourceRequest struct {
	location
	Revision string `json:"revision"`
	Path     string `json:"path"`
	Line     int    `json:"line,omitempty"`
	End      int    `json:"end,omitempty"`
	MaxLines int    `json:"max_lines,omitempty"`
}

type sourceResponse struct {
	Path      string `json:"path"`
	Start     int    `json:"start"`
	End       int    `json:"end"`
	Total     int    `json:"total"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated"`
}

func goSourceID(data []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// SQLite export v1 has no content digest. Reuse the file metadata already
// checked against the manifest without reading every file in a CGR workspace.
func cgrSourceID(fi fs.FileInfo) string {
	return fmt.Sprintf("%d/%d", fi.Size(), fi.ModTime().UnixNano())
}

// Source is readable only for files present in the current snapshot. This keeps
// excluded directories and unlisted files out of the browser's reach.
func (p *plugin) handleSource(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	var in sourceRequest
	if err := pluginsdk.Decode(req, &in); err != nil {
		return nil, bad(err.Error())
	}
	root, err := p.workspace(ctx, req.ContextID, in.location)
	if err != nil {
		return nil, err
	}
	pr := p.cached(root)
	if pr == nil || in.Revision == "" || pr.Revision != in.Revision {
		return nil, pluginsdk.ErrCode("code_snapshot_expired", "工作区快照已更新或失效，请先刷新地图")
	}
	path := in.Path
	if !fs.ValidPath(path) || path == "." || !filepath.IsLocal(path) || strings.ContainsAny(path, "\\:") {
		return nil, bad("源码路径必须是工作区内的相对路径")
	}
	if n := pr.graph.byID[path]; n == nil || n.kind != "file" {
		return nil, bad("源码路径不在当前快照中")
	}
	workspace, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer workspace.Close()
	info, err := workspace.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, pluginsdk.ErrCode("code_source_unavailable", "源码文件不存在或不可读取")
	}
	f, err := workspace.Open(path)
	if err != nil {
		return nil, pluginsdk.ErrCode("code_source_unavailable", "无法打开源码文件")
	}
	defer f.Close()
	data, readErr := io.ReadAll(io.LimitReader(f, maxSourceFileBytes+1))
	if readErr != nil {
		return nil, pluginsdk.ErrCode("code_source_unavailable", "读取源码失败")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var id string
	if pr.Backend == "cgr" {
		after, err := f.Stat()
		if err != nil || !os.SameFile(info, after) || cgrSourceID(info) != cgrSourceID(after) {
			return nil, pluginsdk.ErrCode("code_snapshot_expired", "源码已变更，请同步 CodeGraph 并刷新地图")
		}
		id = cgrSourceID(after)
	} else {
		id = goSourceID(data)
	}
	if pr.sources[path] != id {
		return nil, pluginsdk.ErrCode("code_snapshot_expired", "源码已变更，请刷新地图后再查看")
	}
	truncated := false
	if len(data) > maxSourceFileBytes {
		data = data[:maxSourceFileBytes]
		truncated = true
	}
	text := strings.TrimSuffix(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	total := strings.Count(text, "\n") + 1
	start := in.Line
	if start < 1 {
		start = 1
	}
	if start > total {
		return json.Marshal(sourceResponse{Path: path, Start: start, End: start - 1, Total: total})
	}
	end := in.End
	if end < start {
		end = total
	}
	if end > total {
		end = total
	}
	maxLines := in.MaxLines
	if maxLines <= 0 {
		maxLines = defaultSourceLines
	}
	if maxLines > maxSourceLines {
		maxLines = maxSourceLines
	}
	if end-start+1 > maxLines {
		end = start + maxLines - 1
		truncated = true
	}
	var out strings.Builder
	actualEnd := start - 1
	// Avoid allocating one string header for every newline in a large file.
	i := 0
	for line := range strings.SplitSeq(text, "\n") {
		i++
		if i < start {
			continue
		}
		if i > end {
			break
		}
		if i > start {
			if out.Len()+1+len(line) > maxSourceBytes {
				truncated = true
				break
			}
			out.WriteByte('\n')
		} else if len(line) > maxSourceBytes {
			cut := maxSourceBytes
			for cut > 0 && !utf8.RuneStart(line[cut]) {
				cut--
			}
			line = line[:cut]
			truncated = true
		}
		out.WriteString(line)
		actualEnd = i
	}
	return json.Marshal(sourceResponse{
		Path: path, Start: start, End: actualEnd, Total: total, Content: out.String(), Truncated: truncated,
	})
}
