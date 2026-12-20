package agent

// Shared run budget and per-request research context injection. Adapted from
// prtseek v2.1.0 agent/run_budget.go and agent/ctf_research.go (AGPL-3.0) and
// rewritten for Cobble core: budget is attached to a workflow shared by the
// root run and every delegated child, and context is injected after norma's
// compaction at each real (tool-bearing) model request.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"sync/atomic"

	"github.com/Autumn-27/norma/llm"
)

// RunBudget is shared by a foreground turn and all of its delegated sessions.
// It counts logical provider requests, including compaction/continuation calls;
// provider-internal transport retries retain their separate limits.
type RunBudget struct {
	Limit  int64
	OnCall func(int64)
	calls  atomic.Int64
}

func (b *RunBudget) Calls() int64 { return b.calls.Load() }

func (b *RunBudget) reserve() error {
	for {
		used := b.calls.Load()
		if b.Limit > 0 && used >= b.Limit {
			return &ResearchIncompleteError{Status: "budget_exhausted", Detail: fmt.Sprintf("本轮共享模型调用预算已用完（%d 次），请检查现有结果后继续", b.Limit)}
		}
		if b.calls.CompareAndSwap(used, used+1) {
			if b.OnCall != nil {
				b.OnCall(used + 1)
			}
			return nil
		}
	}
}

type runProvider struct {
	llm.Provider
	engine *Engine
	ar     *activeRun
}

func (p *runProvider) sealedReply(ctx context.Context, req llm.CompletionRequest) (string, bool) {
	if ctx.Err() != nil || p.ar == nil || p.ar.research == nil || len(req.Tools) == 0 {
		return "", false
	}
	s := p.ar.research.snapshot()
	if s.Status == "completed" || s.Status == "blocked" {
		return s.Summary, true
	}
	return "", false
}

func (p *runProvider) prepare(ctx context.Context, req llm.CompletionRequest) (llm.CompletionRequest, error) {
	if err := ctx.Err(); err != nil {
		return req, err
	}
	if p.ar != nil && !p.ar.deadline.IsZero() && !p.engine.now().Before(p.ar.deadline) {
		return req, &ResearchIncompleteError{Status: "timeout", Detail: "运行时间预算已耗尽，证据与下一步已保留"}
	}
	if p.engine != nil && p.engine.now != nil && p.ar != nil && !p.ar.deadline.IsZero() && !p.engine.now().Before(p.ar.deadline) {
		return req, &ResearchIncompleteError{Status: "timeout", Detail: "运行时间预算已耗尽，证据与下一步已保留"}
	}
	if p.ar != nil && p.ar.workflow != nil && p.ar.workflow.budget != nil {
		if err := p.ar.workflow.budget.reserve(); err != nil {
			return req, err
		}
	}
	if len(req.Tools) == 0 {
		// Compaction/summarizer requests are not research task requests.
		return req, nil
	}
	if p.ar == nil {
		return req, nil
	}
	if p.ar.research != nil {
		if err := p.ar.research.request(ctx); err != nil {
			return req, err
		}
	}
	if p.ar.memory != nil {
		req.System = append(append([]string{}, req.System...), p.ar.memory.ContextSummary())
	}
	if p.ar.research != nil {
		b, _ := json.Marshal(p.ar.research.snapshot())
		req.System = append(req.System, "当前运行状态（宿主数据）："+string(b))
	}
	return req, nil
}

func (p *runProvider) Complete(ctx context.Context, req llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	if text, ok := p.sealedReply(ctx, req); ok {
		if p.ar != nil && p.ar.research != nil {
			st := p.ar.research.snapshot()
			p.engine.noteStop(p.ar, st.Status, "研究状态已收口")
		}
		return llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{llm.TextBlock(text)}}, "end_turn", llm.Usage{}, nil
	}
	req, err := p.prepare(ctx, req)
	if err != nil {
		p.engine.noteStopError(p.ar, err)
		return llm.Message{}, "", llm.Usage{}, err
	}
	return p.Provider.Complete(ctx, req)
}

func (e *Engine) noteStop(ar *activeRun, status, detail string) {
	if ar == nil {
		return
	}
	ar.mu.Lock()
	ar.stopStatus, ar.stopDetail = status, detail
	ar.mu.Unlock()
}

func (e *Engine) noteStopError(ar *activeRun, err error) {
	var inc *ResearchIncompleteError
	if errors.As(err, &inc) {
		e.noteStop(ar, inc.Status, inc.Detail)
	}
}

func (p *runProvider) Stream(ctx context.Context, req llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	return func(yield func(llm.StreamEvent, error) bool) {
		if text, ok := p.sealedReply(ctx, req); ok {
			for _, ev := range []llm.StreamEvent{{Type: llm.SEMessageStart}, {Type: llm.SETextDelta, Text: text}, {Type: llm.SEMessageDelta, StopReason: "end_turn"}, {Type: llm.SEMessageStop}} {
				if !yield(ev, nil) {
					return
				}
			}
			return
		}
		req, err := p.prepare(ctx, req)
		if err != nil {
			p.engine.noteStopError(p.ar, err)
			yield(llm.StreamEvent{}, err)
			return
		}
		for ev, err := range p.Provider.Stream(ctx, req) {
			if !yield(ev, err) {
				return
			}
		}
	}
}

// detachActive removes the session's active-run tracking before the terminal
// DB status becomes visible, so observers that see run.finished/ended_at never
// also observe a stale activeRun entry.
func (e *Engine) detachActive(ar *activeRun) {
	if e == nil || ar == nil {
		return
	}
	e.mu.Lock()
	if cur, ok := e.active[ar.sessionID]; ok && cur.runID == ar.runID {
		delete(e.active, ar.sessionID)
	}
	e.mu.Unlock()
}
