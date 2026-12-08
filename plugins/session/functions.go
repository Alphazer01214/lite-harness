package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

// create 新建会话文件：首行写入 meta，再把 store 注册到内存。
func (p *plugin) create(ctx context.Context, req *createReq) (*Meta, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	workspace, err := p.resolveWorkspace(req.Workspace)
	if err != nil {
		return nil, err
	}
	origin := strings.TrimSpace(req.Origin)
	if origin == "" {
		origin = "agent"
	}
	if len(req.Facts) > 0 {
		if err := validateFacts(req.Facts); err != nil {
			return nil, err
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	for attempt := 0; attempt < 4; attempt++ {
		id, err := newSessionID()
		if err != nil {
			return nil, errHandler(err)
		}
		if p.reg[id] != nil {
			continue
		}
		meta := Meta{
			SessionId:       id,
			Title:           req.Title,
			Workspace:       workspace.Path,
			ParentSessionId: req.ParentSessionID,
			Origin:          origin,
			Model:           strings.TrimSpace(req.Model),
			CreatedAt:       time.Now().UnixMilli(),
		}
		st, err := createStore(p.sessionPath(id), id, meta)
		if err != nil {
			if os.IsExist(err) {
				continue
			}
			return nil, errHandler(err)
		}
		if len(req.Facts) > 0 {
			if _, _, err := st.appendBatch(req.Facts); err != nil {
				st.close()
				_ = os.Remove(p.sessionPath(id))
				return nil, errHandler(err)
			}
		}
		p.reg[id] = st
		p.index[id] = meta
		return &meta, nil
	}
	return nil, pluginsdk.ErrCode(pluginsdk.CodeHandlerError, "could not allocate a unique session id")
}

// newSessionID 用毫秒时间戳加随机后缀，避免并行创建时撞 ID。
func newSessionID() (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("s-%d-%s", time.Now().UnixMilli(), hex.EncodeToString(b[:])), nil
}

func (p *plugin) info(ctx context.Context, req *infoReq) (*infoResp, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	st, err := p.get(req.SessionId)
	if err != nil {
		return nil, err
	}
	meta, factCnt, messageCnt, nextSeq, _ := st.snapshot()
	return &infoResp{Meta: meta, FactCnt: factCnt, MessageCnt: messageCnt, NextSeq: nextSeq}, nil
}

func validateFacts(facts []factIn) error {
	if len(facts) == 0 {
		return pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "facts must be non-empty")
	}
	for i := range facts {
		if strings.TrimSpace(facts[i].Type) == "" {
			return pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "fact.type is required")
		}
	}
	return nil
}

func (p *plugin) appendFacts(ctx context.Context, req *appendReq) (*appendResp, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateFacts(req.Facts); err != nil {
		return nil, err
	}
	st, err := p.get(req.SessionId)
	if err != nil {
		return nil, err
	}
	seqs, nextSeq, err := st.appendBatch(req.Facts)
	if err != nil {
		return nil, errHandler(err)
	}
	return &appendResp{SessionId: st.id, Seqs: seqs, NextSeq: nextSeq}, nil
}

func (p *plugin) update(ctx context.Context, req *updateReq) (*updateResp, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req.Title == nil && req.Pinned == nil && req.Model == nil {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "title, pinned, or model is required")
	}
	var title *string
	if req.Title != nil {
		trimmed := strings.TrimSpace(*req.Title)
		if trimmed == "" {
			return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "title must be non-empty")
		}
		title = &trimmed
	}
	var model *string
	if req.Model != nil {
		trimmed := strings.TrimSpace(*req.Model)
		if trimmed == "" {
			return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "model must be non-empty")
		}
		model = &trimmed
	}
	st, err := p.get(req.SessionId)
	if err != nil {
		return nil, err
	}
	meta, err := st.updateMeta(title, req.Pinned, model)
	if err != nil {
		return nil, errHandler(err)
	}
	p.mu.Lock()
	p.index[st.id] = meta
	p.mu.Unlock()
	return &updateResp{Meta: meta}, nil
}

// truncateSession 把边界 user message 之后的所有 facts 就地丢弃（就地回退）。
// 被丢弃的分支不保留；需要保留历史时用 forkSession。
func (p *plugin) truncateSession(ctx context.Context, req *truncateReq) (*truncateResp, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req.AfterSeq <= 0 {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "after_seq must be positive")
	}
	st, err := p.get(req.SessionId)
	if err != nil {
		return nil, err
	}
	if err := st.truncateAfter(req.AfterSeq); err != nil {
		if errors.Is(err, errBoundaryNotFound) || errors.Is(err, errBoundaryNotUserMessage) {
			return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, err.Error())
		}
		return nil, errHandler(err)
	}
	_, _, _, nextSeq, _ := st.snapshot()
	return &truncateResp{
		SessionId: st.id,
		Truncated: true,
		Boundary:  req.AfterSeq,
		NextSeq:   nextSeq,
	}, nil
}

// forkSession 从边界 user message 复制会话到新的子会话（分支回退）。
// 原会话保持不动，父 meta 登记分支列表；子会话继承 workspace 与 model。
func (p *plugin) forkSession(ctx context.Context, req *forkReq) (*forkResp, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	st, err := p.get(req.SessionId)
	if err != nil {
		return nil, err
	}
	sourceMeta, _, _, _, _ := st.snapshot()
	facts, _, err := st.readFacts()
	if err != nil {
		return nil, errHandler(err)
	}

	boundary := req.AfterSeq
	if boundary <= 0 {
		for i := len(facts) - 1; i >= 0; i-- {
			if facts[i].Type == TypeMessage && facts[i].Role == pluginsdk.RoleUser {
				boundary = facts[i].Seq
				break
			}
		}
		if boundary <= 0 {
			return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "session has no user message to branch from")
		}
	} else {
		found := false
		for _, f := range facts {
			if f.Seq == boundary {
				if f.Type != TypeMessage || f.Role != pluginsdk.RoleUser {
					return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, errBoundaryNotUserMessage.Error())
				}
				found = true
				break
			}
		}
		if !found {
			return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, errBoundaryNotFound.Error())
		}
	}

	copied := make([]factIn, 0, len(facts))
	for _, f := range facts {
		if f.Seq > boundary {
			continue
		}
		copied = append(copied, factIn{
			Type:        f.Type,
			Role:        f.Role,
			TextContent: f.TextContent,
			Reasoning:   f.Reasoning,
			Files:       f.Files,
			ToolCalls:   f.ToolCalls,
			ToolCallID:  f.ToolCallID,
			Meta:        f.Meta,
			Timestamp:   f.Timestamp,
		})
	}

	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = strings.TrimSpace(sourceMeta.Title)
		if title == "" {
			title = "会话"
		}
		title = title + "（分支）"
	}
	newMeta, err := p.create(ctx, &createReq{
		Title:           title,
		Workspace:       sourceMeta.Workspace,
		ParentSessionID: sourceMeta.SessionId,
		Origin:          sourceMeta.Origin,
		Model:           sourceMeta.Model,
		Facts:           copied,
	})
	if err != nil {
		return nil, err
	}
	if _, err := st.addChild(newMeta.SessionId); err != nil {
		return nil, errHandler(err)
	}
	parentMeta, _, _, _, _ := st.snapshot()
	p.mu.Lock()
	p.index[st.id] = parentMeta
	p.mu.Unlock()
	return &forkResp{Meta: *newMeta, CopiedFacts: len(copied)}, nil
}

func (p *plugin) deleteSession(ctx context.Context, req *deleteReq) (*deleteResp, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(req.SessionId)
	if id == "" {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "session_id is required")
	}

	p.mu.Lock()
	_, ok := p.index[id]
	st := p.reg[id]
	delete(p.reg, id)
	delete(p.index, id)
	p.mu.Unlock()
	if !ok {
		if st != nil {
			st.close()
		}
		return nil, errSessionNotFound(id)
	}
	if st != nil {
		st.close()
	}
	if err := os.Remove(p.sessionPath(id)); err != nil && !os.IsNotExist(err) {
		return nil, errHandler(err)
	}
	return &deleteResp{SessionId: id, Deleted: true}, nil
}

func (p *plugin) facts(ctx context.Context, req *factsReq) (*factsResp, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	st, err := p.get(req.SessionId)
	if err != nil {
		return nil, err
	}
	facts, nextSeq, err := st.readFacts()
	if err != nil {
		return nil, errHandler(err)
	}

	typeSet := make(map[string]bool, len(req.Types))
	for _, t := range req.Types {
		typeSet[t] = true
	}
	matched := make([]Fact, 0, len(facts))
	for _, f := range facts {
		if req.AfterSeq > 0 && f.Seq <= req.AfterSeq {
			continue
		}
		if req.BeforeSeq > 0 && f.Seq >= req.BeforeSeq {
			continue
		}
		if len(typeSet) > 0 && !typeSet[f.Type] {
			continue
		}
		matched = append(matched, f)
	}
	out := factsResp{Facts: []Fact{}, NextSeq: nextSeq, Total: len(facts)}
	start := 0
	if req.Limit > 0 && len(matched) > req.Limit {
		out.HasMore = true
		if req.AfterSeq > 0 {
			matched = matched[:req.Limit]
		} else {
			// 无前向游标时取最新的一页：记录面板只关心最近的事实。
			start = len(matched) - req.Limit
		}
	}
	out.Facts = matched[start:]
	trimFactFiles(out.Facts)
	return &out, nil
}

// maxInlineFileBytes bounds binary payloads per response. Base64 inflates by
// 4/3, so 8 MiB of raw bytes stays safely under the 16 MiB frame limit while
// leaving room for text.
const maxInlineFileBytes = 8 << 20

// trimFileBudget walks newest → oldest, handing each file from a shared
// budget. Over-budget binaries are dropped but keep their metadata so the UI
// can render a placeholder instead of losing the row.
func trimFileBudget(files []pluginsdk.File, budget *int) {
	for i := range files {
		file := &files[i]
		if len(file.Data) == 0 {
			continue
		}
		if *budget <= 0 || len(file.Data) > *budget {
			file.Data = nil
			file.Omitted = true
			continue
		}
		*budget -= len(file.Data)
	}
}

// trimInlineFileData applies the shared budget to a newest-first ordered list.
func trimFactFiles(facts []Fact) {
	budget := maxInlineFileBytes
	for i := len(facts) - 1; i >= 0; i-- {
		trimFileBudget(facts[i].Files, &budget)
	}
}

func trimMessageFiles(messages []messageItem) {
	budget := maxInlineFileBytes
	for i := len(messages) - 1; i >= 0; i-- {
		trimFileBudget(messages[i].Files, &budget)
	}
}

// listSessions 返回指定 workspace 的会话；未指定时使用当前选中项。
// 选中 workspace 的会话文件在返回前已按需打开，因此计数是完整的。
func (p *plugin) listSessions(ctx context.Context, req *listReq) (*listResp, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	workspacePath := strings.TrimSpace(req.Workspace)
	if workspacePath == "" {
		selected, ok := p.workspaces.current()
		if !ok {
			return &listResp{Sessions: []sessionSummary{}}, nil
		}
		workspacePath = selected.Path
	} else {
		record, ok := p.workspaces.info(workspacePath)
		if !ok {
			return nil, errWorkspaceNotFound(workspacePath)
		}
		workspacePath = record.Path
	}

	p.loadWorkspace(workspacePath)

	p.mu.Lock()
	out := make([]sessionSummary, 0)
	key := workspacePathKey(workspacePath)
	for id, meta := range p.index {
		if workspacePathKey(meta.Workspace) != key {
			continue
		}
		if !req.IncludeSubagents && meta.Origin == "subagent" {
			continue
		}
		summary := sessionSummary{Meta: meta}
		if st := p.reg[id]; st != nil {
			current, factCnt, messageCnt, nextSeq, lastTs := st.snapshot()
			summary.Meta = current
			summary.FactCnt = factCnt
			summary.MessageCnt = messageCnt
			summary.NextSeq = nextSeq
			summary.LastTs = lastTs
		}
		out = append(out, summary)
	}
	p.mu.Unlock()

	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Pinned != b.Pinned {
			return a.Pinned
		}
		if a.LastTs != b.LastTs {
			return a.LastTs > b.LastTs
		}
		if a.CreatedAt != b.CreatedAt {
			return a.CreatedAt > b.CreatedAt
		}
		return a.SessionId > b.SessionId
	})
	return &listResp{Workspace: workspacePath, Sessions: out}, nil
}

func (p *plugin) messages(ctx context.Context, req *messagesReq) (*messageResp, error) {
	st, err := p.get(req.SessionId)
	if err != nil {
		return nil, err
	}
	facts, _, err := st.readFacts()
	if err != nil {
		return nil, errHandler(err)
	}
	messages := make([]messageItem, 0, len(facts))
	total := 0
	for _, f := range facts {
		if f.Type != TypeMessage || f.Role == "" {
			continue
		}
		total++
		if req.AfterSeq > 0 && f.Seq <= req.AfterSeq {
			continue
		}
		if req.BeforeSeq > 0 && f.Seq >= req.BeforeSeq {
			continue
		}
		messages = append(messages, messageItem{
			ChatMessage: pluginsdk.ChatMessage{
				Seq:        f.Seq,
				Role:       f.Role,
				Text:       f.TextContent,
				Reasoning:  f.Reasoning,
				Files:      f.Files,
				ToolCalls:  f.ToolCalls,
				ToolCallID: f.ToolCallID,
				Timestamp:  f.Timestamp,
			},
			Meta: f.Meta,
		})
	}
	hasMore := false
	if req.Limit > 0 && len(messages) > req.Limit {
		hasMore = true
		if req.AfterSeq > 0 {
			// 游标之后按时间正序取最早一页，供前端增量追加。
			messages = messages[:req.Limit]
		} else {
			// 默认页和 before_seq 页取最新一批。
			messages = messages[len(messages)-req.Limit:]
		}
	}
	trimMessageFiles(messages)
	return &messageResp{Messages: messages, Total: total, HasMore: hasMore}, nil
}
func errHandler(err error) error {
	return pluginsdk.ErrCode(pluginsdk.CodeHandlerError, err.Error())
}
