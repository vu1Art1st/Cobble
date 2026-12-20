package agent

// Phase 5 prompt variables: a small, real Go-template surface on the editable
// role prompt. Fixed method cards, evidence priority, collaboration and the
// research protocol are appended by the host after rendering and can never be
// overridden by a variable or template. Adapted from prtseek v2.1.0
// agent/prompt.go prompt-variable/Now-pinning behavior (AGPL-3.0).

import (
	"bytes"
	"fmt"
	"strings"
	"text/template"
	"time"

	"cobble/internal/blackboard"
)

const rolePromptStampLayout = "2006-01-02 15:04:05 MST"

// RolePromptVars is the only variable surface available to editable role
// prompts. Unknown fields fail validation/rendering instead of leaking typos.
type RolePromptVars struct {
	Now       string
	NowTurn   string
	AgentKey  string
	Workspace string
}

var rolePromptVariableDocs = map[string]string{
	"Now":       "会话首轮固定的时间戳（同一会话各轮前缀字节稳定）",
	"NowTurn":   "每轮刷新时间戳（会降低前缀缓存命中；按需使用）",
	"AgentKey":  "当前角色 key（triage/command/solver/writeup）",
	"Workspace": "当前会话可写工作区绝对路径",
}

func sampleRolePromptVars(roleKey, workspace string) RolePromptVars {
	const sample = "2026-01-01 00:00:00 UTC"
	return RolePromptVars{Now: sample, NowTurn: sample, AgentKey: roleKey, Workspace: workspace}
}

func validateRolePromptTemplate(prompt string) error {
	if strings.TrimSpace(prompt) == "" {
		return nil
	}
	t, err := template.New("role-prompt").Option("missingkey=error").Parse(prompt)
	if err != nil {
		return fmt.Errorf("%w: system prompt template is invalid: %v", ErrInvalidInput, err)
	}
	var out bytes.Buffer
	if err := t.Execute(&out, RolePromptVars{
		Now: "2026-01-01 00:00:00 UTC", NowTurn: "2026-01-01 00:00:00 UTC",
		AgentKey: "solver", Workspace: "/tmp/workspace",
	}); err != nil {
		return fmt.Errorf("%w: system prompt template uses an unknown/invalid variable: %v", ErrInvalidInput, err)
	}
	return nil
}

// renderRolePromptTemplate renders the editable prompt. On malformed templates
// the caller gets an error and a safe fallback prompt is used by the runtime.
func renderRolePromptTemplate(prompt string, vars RolePromptVars) (string, error) {
	if strings.TrimSpace(prompt) == "" {
		return defaultRolePrompt, nil
	}
	t, err := template.New("role-prompt").Option("missingkey=error").Parse(prompt)
	if err != nil {
		return defaultRolePrompt, err
	}
	var out bytes.Buffer
	if err := t.Execute(&out, vars); err != nil {
		return defaultRolePrompt, err
	}
	return out.String(), nil
}

const defaultRolePrompt = "你是 Cobble 的原生 CTF 研究 Agent，通过受治理工具完成多步分析。"

func rolePromptVarsFor(sess blackboard.AgentSession, roleKey, workspace string, now time.Time) RolePromptVars {
	// Now is pinned to the session's creation timestamp (not wall clock) so it
	// survives restarts and every turn of the same conversation renders the exact
	// same bytes. NowTurn is the only variable that changes per turn.
	created := time.Unix(sess.CreatedAt, 0)
	if sess.CreatedAt == 0 {
		created = now
	}
	return RolePromptVars{
		Now:       created.Format(rolePromptStampLayout),
		NowTurn:   now.Format(rolePromptStampLayout),
		AgentKey:  roleKey,
		Workspace: workspace,
	}
}
