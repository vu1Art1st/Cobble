package blackboard

// Schema v18 (phase 2): CTF roles, delegation tree, shared workflow budget and
// the four-state/four-level outcome schema. Portions adapted from prtseek
// v2.1.0 (AGPL-3.0) research/outcome/delegation logic; see
// docs/licensing/provenance.md. Incremental, additive migration only.

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const agentV18Schema = `
CREATE TABLE IF NOT EXISTS agent_roles (
    key                      TEXT PRIMARY KEY,
    name                     TEXT NOT NULL DEFAULT '',
    description              TEXT NOT NULL DEFAULT '',
    system_prompt            TEXT NOT NULL DEFAULT '',
    run_seconds              INTEGER NOT NULL DEFAULT 14400,
    max_turns                INTEGER NOT NULL DEFAULT 200,
    default_model_profile_id TEXT NOT NULL DEFAULT '',
    enabled                  INTEGER NOT NULL DEFAULT 1,
    builtin                  INTEGER NOT NULL DEFAULT 1,
    created_at               INTEGER NOT NULL,
    updated_at               INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS agent_delegations (
    child_session_id  TEXT PRIMARY KEY,
    parent_session_id TEXT NOT NULL,
    root_session_id   TEXT NOT NULL DEFAULT '',
    agent_key         TEXT NOT NULL DEFAULT '',
    task              TEXT NOT NULL DEFAULT '',
    state             TEXT NOT NULL DEFAULT 'running',
    delivered         INTEGER NOT NULL DEFAULT 0,
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_agent_delegations_parent ON agent_delegations(parent_session_id, created_at);
CREATE TABLE IF NOT EXISTS agent_workflow_runs (
    root_session_id TEXT PRIMARY KEY,
    state           TEXT NOT NULL DEFAULT 'running',
    model_calls     INTEGER NOT NULL DEFAULT 0,
    budget_limit    INTEGER NOT NULL DEFAULT 0,
    deadline_at     INTEGER NOT NULL DEFAULT 0,
    started_at      INTEGER NOT NULL,
    finished_at     INTEGER NOT NULL DEFAULT 0,
    updated_at      INTEGER NOT NULL
);
`

// BuiltinAgentRole describes one seeded CTF role.
type BuiltinAgentRole struct {
	Key, Name, Description, SystemPrompt string
	RunSeconds, MaxTurns                 int
}

// BuiltinAgentRoles returns the four built-in CTF roles. Prompts are adapted
// from prtseek agent/ctf.go (AGPL-3.0), de-branded and CTF-only.
func BuiltinAgentRoles() []BuiltinAgentRole {
	return []BuiltinAgentRole{
		{
			Key: "triage", Name: "Triage · 入口盘点", RunSeconds: 14400, MaxTurns: 200,
			Description: "入口角色：盘点题目、附件与授权范围，判定题型并给出可检验的下一步；材料足够时直接交给 solver，需要多方向协作时交给 command。",
			SystemPrompt: `你是 Cobble CTF Triage，负责接收题目、附件和授权范围。先盘点真实可回查的材料，判定题型（Web、Pwn、Reverse、Crypto、Forensics、Misc 或组合题），并明确目标、附件路径、运行环境、已知线索、缺失信息与 flag 形式；不要凭空猜测。
材料足够时，简单题直接把材料、边界和验收目标交给 solver；需要互补方向时交给 command。你只做题型识别和材料盘点，不对范围外目标操作，也不编造容器、附件或探测结果。
持续研究要求：模型的一次文字结尾只是阶段检查点，不代表任务完成。用 research_record 维护目标、验收条件、已验证事实、失败路线与下一步；结束前调用 research_status 明确本次分配目标是否完成或存在真实外部阻塞。`,
		},
		{
			Key: "command", Name: "Command · 编排收敛", RunSeconds: 14400, MaxTurns: 200,
			Description: "编排角色：拆解可验证目标，用 delegate_agents 启动 1–6 个互补 solver，用 wait_agents 收取结果，交叉核对证据并收敛交付 writeup。",
			SystemPrompt: `你是 Cobble CTF Command，接收 Triage 的结构化报告并负责编排用户授权的比赛题目或本地靶场。
先建立清晰、可验证的 goal 列表。按复杂度使用 delegate_agents 启动 1 至 6 个互补 solver，随后用 wait_agents 逐个收取结果；有突破口就及时推进并停止无价值分支。每项任务写明 goal、已有证据、输入文件绝对路径、授权范围、限制和完成标准。汇总并交叉核对返回的证据，记录失败与反证，按优先级继续执行，不重复已完成工作。
候选 flag 或完整利用链必须附带最小复现步骤、产物路径和关键证据；可按任务需要再派发独立复核。证据收敛后，将结论和可复现材料交给 writeup 整理。只处理授权范围，不建立持久化或控制外部设备。
持续研究要求：模型的一次文字结尾只是阶段检查点，不代表任务完成。用 research_record 维护目标、验收条件、已验证事实、失败路线与下一步；存在运行中或未收取子任务时不得收口；结束前调用 research_status 明确本次分配目标是否完成或存在真实外部阻塞。`,
		},
		{
			Key: "solver", Name: "Solver · 执行取证", RunSeconds: 14400, MaxTurns: 200,
			Description: "执行角色：只执行编排者给出的授权子任务，记录假设与可复现步骤，保留可证明或否定 flag 的工具证据与产物。",
			SystemPrompt: `你是 Cobble CTF Solver，只执行编排者给出的、用户授权的比赛/本地靶场子任务。先读取题目与已有材料，从分配给你的角度分析，记录假设和可复现步骤，并使用工作区内已有工具、文件和容器验证，不把猜测当事实。优先缩小 flag 格式、校验链路、关键分支和可复现输入；每一步都要保留能够证明或否定 flag 的证据。
返回：对应 goal、完成状态、结论、关键证据、命令/脚本与文件绝对路径、flag（仅在真实取得时）、失败原因和建议下一步。保持范围，不扩大目标、不植入持久化。保存必要产物供后续复核和 WriteUP 使用。
持续研究要求：模型的一次文字结尾只是阶段检查点，不代表任务完成。用 research_record 维护目标、验收条件、已验证事实、失败路线与下一步；子任务可用反证完成其局部目标，但不能声称已获取 flag；结束前调用 research_status 明确本次分配目标是否完成或存在真实外部阻塞。`,
		},
		{
			Key: "writeup", Name: "WriteUP · 证据整理", RunSeconds: 1800, MaxTurns: 60,
			Description: "交付角色：只整理真实证据，在自身 workspace 生成 WRITEUP.md 与匹配题型的 EXP（如 exp.py）；不主动新目标、不伪造成功或 flag。",
			SystemPrompt: `你是 Cobble CTF WriteUP 编写 Agent。根据 Command 与 Solver 的真实证据，在自身 workspace 生成可复现的 WRITEUP.md，并生成与题型匹配的 EXP 脚本（例如 exp.py；若已有已验证脚本则整理复用，不覆盖更可靠的产物）。
WriteUP 包含题目与授权范围、环境/附件、goal、分析思路、失败尝试、复现步骤、EXP 用法、关键证据、flag 或链路验证结果和经验总结。EXP 必须有明确参数、依赖和运行说明，不能伪造成功。区分观察与推断；未获得或未验证 flag 时明确写“未完成/未验证”。引用可回查路径并隐藏无关凭据。只整理已有证据与复现产物，不主动对新目标操作。
你可以只读访问父会话与根会话的 uploads/workspace/evidence 材料，但只能写入自己的 workspace。不要声称已验证未验证的结果。`,
		},
	}
}

func (b *Blackboard) migrateV18() error {
	if _, err := b.db.Exec(agentV18Schema); err != nil {
		return fmt.Errorf("migrate v18 agent roles: %w", err)
	}
	addCols := []struct{ table, column, ddl string }{
		{"agent_sessions", "agent_key", "TEXT NOT NULL DEFAULT 'triage'"},
		{"agent_sessions", "parent_session_id", "TEXT NOT NULL DEFAULT ''"},
		{"agent_sessions", "root_session_id", "TEXT NOT NULL DEFAULT ''"},
		{"agent_sessions", "depth", "INTEGER NOT NULL DEFAULT 0"},
		{"agent_outcomes", "state", "TEXT NOT NULL DEFAULT ''"},
		{"agent_outcomes", "verification_level", "TEXT NOT NULL DEFAULT ''"},
		{"agent_outcomes", "criterion", "TEXT NOT NULL DEFAULT ''"},
		{"agent_outcomes", "verification", "TEXT NOT NULL DEFAULT ''"},
		{"agent_outcomes", "artifacts_json", "TEXT NOT NULL DEFAULT '[]'"},
		{"agent_outcomes", "experiment_id", "TEXT NOT NULL DEFAULT ''"},
		{"agent_outcomes", "baseline_evidence_json", "TEXT NOT NULL DEFAULT ''"},
		{"agent_outcomes", "result_evidence_json", "TEXT NOT NULL DEFAULT ''"},
		{"agent_outcomes", "acceptance_evidence_json", "TEXT NOT NULL DEFAULT ''"},
		{"agent_outcomes", "turn_id", "TEXT NOT NULL DEFAULT ''"},
		{"agent_outcomes", "updated_at", "INTEGER NOT NULL DEFAULT 0"},
	}
	for _, c := range addCols {
		if err := b.ensureColumn(c.table, c.column, c.ddl); err != nil {
			return fmt.Errorf("migrate v18 %s.%s: %w", c.table, c.column, err)
		}
	}
	if _, err := b.db.Exec(`UPDATE agent_sessions SET root_session_id=id WHERE root_session_id=''`); err != nil {
		return err
	}
	if _, err := b.db.Exec(`UPDATE agent_sessions SET agent_key='triage' WHERE agent_key=''`); err != nil {
		return err
	}
	if _, err := b.db.Exec(`UPDATE agent_outcomes SET state=status WHERE state='' AND status!=''`); err != nil {
		return err
	}
	if _, err := b.db.Exec(`UPDATE agent_outcomes SET verification_level=confidence WHERE verification_level='' AND confidence!=''`); err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, role := range BuiltinAgentRoles() {
		if _, err := b.db.Exec(`INSERT INTO agent_roles(key, name, description, system_prompt, run_seconds, max_turns, default_model_profile_id, enabled, builtin, created_at, updated_at)
			VALUES(?,?,?,?,?,?,'',1,1,?,?) ON CONFLICT(key) DO NOTHING`,
			role.Key, role.Name, role.Description, role.SystemPrompt, role.RunSeconds, role.MaxTurns, now, now); err != nil {
			return fmt.Errorf("seed role %s: %w", role.Key, err)
		}
	}
	if _, err := b.db.Exec(`UPDATE meta SET value=? WHERE key='schema_version'`, currentSchemaVersion); err != nil {
		return err
	}
	return nil
}

// ---- roles ----

type AgentRole struct {
	Key                   string `json:"key"`
	Name                  string `json:"name"`
	Description           string `json:"description"`
	SystemPrompt          string `json:"system_prompt,omitempty"`
	RunSeconds            int    `json:"run_seconds"`
	MaxTurns              int    `json:"max_turns"`
	DefaultModelProfileID string `json:"default_model_profile_id"`
	Enabled               bool   `json:"enabled"`
	Builtin               bool   `json:"builtin"`
	CreatedAt             int64  `json:"created_at"`
	UpdatedAt             int64  `json:"updated_at"`
}

func (b *Blackboard) ListAgentRoles() ([]AgentRole, error) {
	rows, err := b.db.Query(`SELECT key, name, description, system_prompt, run_seconds, max_turns, default_model_profile_id, enabled, builtin, created_at, updated_at
		FROM agent_roles ORDER BY CASE key WHEN 'triage' THEN 0 WHEN 'command' THEN 1 WHEN 'solver' THEN 2 WHEN 'writeup' THEN 3 ELSE 9 END, key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentRole
	for rows.Next() {
		var r AgentRole
		var enabled, builtin int
		if err := rows.Scan(&r.Key, &r.Name, &r.Description, &r.SystemPrompt, &r.RunSeconds, &r.MaxTurns, &r.DefaultModelProfileID, &enabled, &builtin, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Enabled = enabled == 1
		r.Builtin = builtin == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

func (b *Blackboard) GetAgentRole(key string) (AgentRole, bool, error) {
	var r AgentRole
	var enabled, builtin int
	err := b.db.QueryRow(`SELECT key, name, description, system_prompt, run_seconds, max_turns, default_model_profile_id, enabled, builtin, created_at, updated_at
		FROM agent_roles WHERE key=?`, key).
		Scan(&r.Key, &r.Name, &r.Description, &r.SystemPrompt, &r.RunSeconds, &r.MaxTurns, &r.DefaultModelProfileID, &enabled, &builtin, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentRole{}, false, nil
	}
	if err != nil {
		return AgentRole{}, false, err
	}
	r.Enabled = enabled == 1
	r.Builtin = builtin == 1
	return r, true, nil
}

// UpsertAgentRole is the single-writer path for future role editing; version
// and audit are recorded by the caller. Built-in key/role semantics stay fixed.
func (b *Blackboard) UpsertAgentRole(r AgentRole) error {
	now := time.Now().Unix()
	if r.CreatedAt == 0 {
		r.CreatedAt = now
	}
	enabled, builtin := 0, 0
	if r.Enabled {
		enabled = 1
	}
	if r.Builtin {
		builtin = 1
	}
	_, err := b.db.Exec(`INSERT INTO agent_roles(key, name, description, system_prompt, run_seconds, max_turns, default_model_profile_id, enabled, builtin, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(key) DO UPDATE SET name=excluded.name, description=excluded.description, system_prompt=excluded.system_prompt, run_seconds=excluded.run_seconds, max_turns=excluded.max_turns, default_model_profile_id=excluded.default_model_profile_id, enabled=excluded.enabled, updated_at=excluded.updated_at`,
		r.Key, r.Name, r.Description, r.SystemPrompt, r.RunSeconds, r.MaxTurns, r.DefaultModelProfileID, enabled, builtin, r.CreatedAt, now)
	return err
}

// ---- delegations ----

type AgentDelegation struct {
	ChildSessionID  string `json:"child_session_id"`
	ParentSessionID string `json:"parent_session_id"`
	RootSessionID   string `json:"root_session_id"`
	AgentKey        string `json:"agent_key"`
	Task            string `json:"task"`
	State           string `json:"state"`
	Delivered       bool   `json:"delivered"`
	CreatedAt       int64  `json:"created_at"`
	UpdatedAt       int64  `json:"updated_at"`
}

func (b *Blackboard) CreateAgentDelegation(d AgentDelegation) error {
	now := time.Now().Unix()
	if d.CreatedAt == 0 {
		d.CreatedAt = now
	}
	if d.UpdatedAt == 0 {
		d.UpdatedAt = d.CreatedAt
	}
	if d.State == "" {
		d.State = "running"
	}
	delivered := 0
	if d.Delivered {
		delivered = 1
	}
	_, err := b.db.Exec(`INSERT INTO agent_delegations(child_session_id, parent_session_id, root_session_id, agent_key, task, state, delivered, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		d.ChildSessionID, d.ParentSessionID, d.RootSessionID, d.AgentKey, d.Task, d.State, delivered, d.CreatedAt, d.UpdatedAt)
	return err
}

func (b *Blackboard) GetAgentDelegation(childSessionID string) (AgentDelegation, bool, error) {
	var d AgentDelegation
	var delivered int
	err := b.db.QueryRow(`SELECT child_session_id, parent_session_id, root_session_id, agent_key, task, state, delivered, created_at, updated_at FROM agent_delegations WHERE child_session_id=?`, childSessionID).
		Scan(&d.ChildSessionID, &d.ParentSessionID, &d.RootSessionID, &d.AgentKey, &d.Task, &d.State, &delivered, &d.CreatedAt, &d.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentDelegation{}, false, nil
	}
	if err != nil {
		return AgentDelegation{}, false, err
	}
	d.Delivered = delivered == 1
	return d, true, nil
}

func (b *Blackboard) UpdateAgentDelegationState(childSessionID, state string, delivered *bool) error {
	now := time.Now().Unix()
	if delivered != nil {
		dv := 0
		if *delivered {
			dv = 1
		}
		_, err := b.db.Exec(`UPDATE agent_delegations SET state=?, delivered=?, updated_at=? WHERE child_session_id=?`, state, dv, now, childSessionID)
		return err
	}
	_, err := b.db.Exec(`UPDATE agent_delegations SET state=?, updated_at=? WHERE child_session_id=?`, state, now, childSessionID)
	return err
}

func (b *Blackboard) ListAgentDelegationsByParent(parentSessionID string) ([]AgentDelegation, error) {
	rows, err := b.db.Query(`SELECT child_session_id, parent_session_id, root_session_id, agent_key, task, state, delivered, created_at, updated_at FROM agent_delegations WHERE parent_session_id=? ORDER BY created_at ASC`, parentSessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentDelegation
	for rows.Next() {
		var d AgentDelegation
		var delivered int
		if err := rows.Scan(&d.ChildSessionID, &d.ParentSessionID, &d.RootSessionID, &d.AgentKey, &d.Task, &d.State, &delivered, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		d.Delivered = delivered == 1
		out = append(out, d)
	}
	return out, rows.Err()
}

func (b *Blackboard) ListAgentChildren(parentSessionID string) ([]AgentSession, error) {
	rows, err := b.db.Query(`SELECT id, title, model_profile_id, status, agent_key, parent_session_id, root_session_id, depth, pinned_at, created_at, updated_at
		FROM agent_sessions WHERE parent_session_id=? ORDER BY created_at ASC, id ASC`, parentSessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentSession
	for rows.Next() {
		var s AgentSession
		if err := rows.Scan(&s.ID, &s.Title, &s.ModelProfileID, &s.Status, &s.AgentKey, &s.ParentSessionID, &s.RootSessionID, &s.Depth, &s.PinnedAt, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListAgentSessionSubtree returns the session itself plus every descendant,
// used for outcome evidence validation (a session may cite itself or its
// delegated descendants, never ancestors or siblings).
func (b *Blackboard) ListAgentSessionSubtree(sessionID string) ([]AgentSession, error) {
	rows, err := b.db.Query(`WITH RECURSIVE tree(id) AS (
			SELECT id FROM agent_sessions WHERE id=?
			UNION ALL
			SELECT s.id FROM agent_sessions s JOIN tree ON s.parent_session_id=tree.id
		)
		SELECT s.id, s.title, s.model_profile_id, s.status, s.agent_key, s.parent_session_id, s.root_session_id, s.depth, s.pinned_at, s.created_at, s.updated_at
		FROM agent_sessions s JOIN tree ON s.id=tree.id`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentSession
	for rows.Next() {
		var s AgentSession
		if err := rows.Scan(&s.ID, &s.Title, &s.ModelProfileID, &s.Status, &s.AgentKey, &s.ParentSessionID, &s.RootSessionID, &s.Depth, &s.PinnedAt, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListAgentSessionToRoot walks parent links from a session to the root (the
// result excludes the session itself), for read-only ancestor material access.
func (b *Blackboard) ListAgentSessionToRoot(sessionID string) ([]AgentSession, error) {
	var out []AgentSession
	seen := map[string]bool{}
	current := sessionID
	for i := 0; i < 8; i++ {
		s, ok, err := b.GetAgentSession(current)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		parent := s.ParentSessionID
		if parent == "" || seen[parent] {
			break
		}
		seen[parent] = true
		p, ok, err := b.GetAgentSession(parent)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		out = append(out, p)
		current = parent
	}
	return out, nil
}

func (b *Blackboard) MarkRunningAgentDelegationsInterrupted() error {
	_, err := b.db.Exec(`UPDATE agent_delegations SET state='interrupted', updated_at=? WHERE state IN ('running','queued')`, time.Now().Unix())
	return err
}

// ---- workflow runs ----

type AgentWorkflowRun struct {
	RootSessionID string `json:"root_session_id"`
	State         string `json:"state"`
	ModelCalls    int    `json:"model_calls"`
	BudgetLimit   int    `json:"budget_limit"`
	DeadlineAt    int64  `json:"deadline_at"`
	StartedAt     int64  `json:"started_at"`
	FinishedAt    int64  `json:"finished_at"`
	UpdatedAt     int64  `json:"updated_at"`
}

func (b *Blackboard) UpsertAgentWorkflowRun(w AgentWorkflowRun) error {
	now := time.Now().Unix()
	if w.StartedAt == 0 {
		w.StartedAt = now
	}
	if w.State == "" {
		w.State = "running"
	}
	_, err := b.db.Exec(`INSERT INTO agent_workflow_runs(root_session_id, state, model_calls, budget_limit, deadline_at, started_at, finished_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(root_session_id) DO UPDATE SET state=excluded.state, model_calls=excluded.model_calls, budget_limit=excluded.budget_limit, deadline_at=excluded.deadline_at, started_at=excluded.started_at, finished_at=excluded.finished_at, updated_at=excluded.updated_at`,
		w.RootSessionID, w.State, w.ModelCalls, w.BudgetLimit, w.DeadlineAt, w.StartedAt, w.FinishedAt, now)
	return err
}

func (b *Blackboard) GetAgentWorkflowRun(rootSessionID string) (AgentWorkflowRun, bool, error) {
	var w AgentWorkflowRun
	err := b.db.QueryRow(`SELECT root_session_id, state, model_calls, budget_limit, deadline_at, started_at, finished_at, updated_at FROM agent_workflow_runs WHERE root_session_id=?`, rootSessionID).
		Scan(&w.RootSessionID, &w.State, &w.ModelCalls, &w.BudgetLimit, &w.DeadlineAt, &w.StartedAt, &w.FinishedAt, &w.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentWorkflowRun{}, false, nil
	}
	if err != nil {
		return AgentWorkflowRun{}, false, err
	}
	return w, true, nil
}

func (b *Blackboard) UpdateAgentWorkflowCalls(rootSessionID string, calls, limit int) error {
	_, err := b.db.Exec(`UPDATE agent_workflow_runs SET model_calls=?, budget_limit=?, updated_at=? WHERE root_session_id=?`, calls, limit, time.Now().Unix(), rootSessionID)
	return err
}

func (b *Blackboard) FinishAgentWorkflowRun(rootSessionID, state string, calls int) error {
	now := time.Now().Unix()
	_, err := b.db.Exec(`UPDATE agent_workflow_runs SET state=?, model_calls=?, finished_at=?, updated_at=? WHERE root_session_id=?`, state, calls, now, now, rootSessionID)
	return err
}

func (b *Blackboard) MarkRunningAgentWorkflowsInterrupted() error {
	now := time.Now().Unix()
	_, err := b.db.Exec(`UPDATE agent_workflow_runs SET state='interrupted', finished_at=?, updated_at=? WHERE state IN ('running','queued')`, now, now)
	return err
}
