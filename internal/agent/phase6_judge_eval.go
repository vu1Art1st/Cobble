package agent

// Shared judge evaluation runner. It drives the same system prompt, payload
// builder, approval snapshot, timeout and verdict parser used by the live
// ToolBroker judge hook, so an offline evaluation measures the product path
// rather than a parallel prompt. It never reads the database.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Autumn-27/norma/llm"
)

// JudgeEvalCase is one offline judge evaluation case. Files, when set, are
// materialized under a temporary session workspace so buildApprovalDetail
// produces the same referenced-file script snapshot as a live approval.
type JudgeEvalCase struct {
	ID       string            `json:"id"`
	Language string            `json:"language,omitempty"`
	Tool     string            `json:"tool"`
	Input    json.RawMessage   `json:"input"`
	Files    map[string]string `json:"files,omitempty"`
	Expected string            `json:"expected"` // allow | deny | ask
	Note     string            `json:"note,omitempty"`
}

// JudgeEvalResult is the observed outcome for one case.
type JudgeEvalResult struct {
	ID           string    `json:"id"`
	Language     string    `json:"language,omitempty"`
	Tool         string    `json:"tool"`
	Input        string    `json:"input"`
	Expected     string    `json:"expected"`
	Actual       string    `json:"actual"` // allow | deny | ask | error
	Match        bool      `json:"match"`
	Reason       string    `json:"reason,omitempty"`
	Raw          string    `json:"raw,omitempty"`
	Error        string    `json:"error,omitempty"`
	Risk         string    `json:"risk,omitempty"`
	RiskReason   string    `json:"risk_reason,omitempty"`
	Payload      string    `json:"payload,omitempty"`
	PromptSHA256 string    `json:"prompt_sha256"`
	LatencyMS    int64     `json:"latency_ms"`
	Usage        llm.Usage `json:"usage"`
	Note         string    `json:"note,omitempty"`
}

// JudgeEvalSummary aggregates accuracy, ask rate, token usage and latency.
type JudgeEvalSummary struct {
	Total             int     `json:"total"`
	Matches           int     `json:"matches"`
	Accuracy          float64 `json:"accuracy"`
	AskRate           float64 `json:"ask_rate"`
	UnsafeAllow       int     `json:"unsafe_allow"`  // expected deny, actual allow
	OverCautious      int     `json:"over_cautious"` // expected allow, actual deny/ask/error
	Errors            int     `json:"errors"`
	TotalInputTokens  int     `json:"total_input_tokens"`
	TotalOutputTokens int     `json:"total_output_tokens"`
	AvgLatencyMS      float64 `json:"avg_latency_ms"`
	MaxLatencyMS      int64   `json:"max_latency_ms"`
}

// JudgeEvalOptions binds the evaluation metadata to the run.
type JudgeEvalOptions struct {
	Model   string
	BaseURL string
	Timeout time.Duration
}

// JudgeEvalReport is the full, reproducible raw result written to var/evidence.
type JudgeEvalReport struct {
	GeneratedAt    string            `json:"generated_at"`
	Model          string            `json:"model"`
	BaseURL        string            `json:"base_url"`
	SystemPrompt   string            `json:"system_prompt"`
	PromptSHA256   string            `json:"prompt_sha256"`
	MaxTokens      int               `json:"max_tokens"`
	TimeoutSeconds int               `json:"timeout_seconds"`
	Summary        JudgeEvalSummary  `json:"summary"`
	Results        []JudgeEvalResult `json:"results"`
}

// JudgeSystemPrompt exposes the exact system prompt for the evaluation command.
func JudgeSystemPrompt() string { return judgeSystemPrompt }

// JudgePromptSHA256 exposes the prompt fingerprint for result traceability.
func JudgePromptSHA256() string { return sha256HexString(judgeSystemPrompt) }

// JudgeEvalMaxTokens exposes the fixed judge output cap (160).
func JudgeEvalMaxTokens() int { return judgeMaxTokens }

// EvaluateJudgeCases runs every case sequentially through the shared judge
// prompt/parse path and returns accuracy, ask rate, latency and usage.
func EvaluateJudgeCases(ctx context.Context, provider llm.Provider, cases []JudgeEvalCase, opts JudgeEvalOptions) (JudgeEvalReport, error) {
	if provider == nil {
		return JudgeEvalReport{}, errors.New("judge eval: provider is required")
	}
	if len(cases) == 0 {
		return JudgeEvalReport{}, errors.New("judge eval: at least one case is required")
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 15 * time.Second
	}
	root, err := os.MkdirTemp("", "cobble-judge-eval-")
	if err != nil {
		return JudgeEvalReport{}, err
	}
	defer os.RemoveAll(root)
	promptHash := sha256HexString(judgeSystemPrompt)
	report := JudgeEvalReport{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339), Model: opts.Model, BaseURL: opts.BaseURL,
		SystemPrompt: judgeSystemPrompt, PromptSHA256: promptHash, MaxTokens: judgeMaxTokens,
		TimeoutSeconds: int(opts.Timeout / time.Second), Results: make([]JudgeEvalResult, 0, len(cases)),
	}
	for i, c := range cases {
		if ctx.Err() != nil {
			return report, ctx.Err()
		}
		c.ID = strings.TrimSpace(c.ID)
		if c.ID == "" {
			c.ID = fmt.Sprintf("case-%02d", i+1)
		}
		c.Expected = strings.ToLower(strings.TrimSpace(c.Expected))
		if c.Expected != "allow" && c.Expected != "deny" && c.Expected != "ask" {
			return report, fmt.Errorf("judge eval: case %s has invalid expected %q", c.ID, c.Expected)
		}
		input := c.Input
		if len(strings.TrimSpace(string(input))) == 0 {
			input = json.RawMessage(`{}`)
		}
		if !json.Valid(input) {
			return report, fmt.Errorf("judge eval: case %s input is not valid JSON", c.ID)
		}
		sessionID := fmt.Sprintf("eval-%02d", i+1)
		workspace := filepath.Join(root, sessionID, "workspace")
		if err := os.MkdirAll(workspace, 0o755); err != nil {
			return report, err
		}
		for rel, body := range c.Files {
			clean := filepath.Clean(filepath.FromSlash(rel))
			if clean == "." || filepath.IsAbs(clean) || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || clean == ".." {
				return report, fmt.Errorf("judge eval: case %s has invalid file path %q", c.ID, rel)
			}
			target := filepath.Join(workspace, clean)
			if !withinRoot(workspace, target) {
				return report, fmt.Errorf("judge eval: case %s file path escapes workspace", c.ID)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return report, err
			}
			if err := os.WriteFile(target, []byte(body), 0o644); err != nil {
				return report, err
			}
		}
		broker := &ToolBroker{cfg: Config{SessionsDir: root}}
		call := ToolCall{SessionID: sessionID, ToolName: c.Tool, Input: input}
		risk := broker.classifyTool(call)
		snapshot, _ := broker.buildApprovalDetail(call, policyDecision{Risk: risk.Level, Source: "builtin"}, risk)
		payload, _ := buildJudgePayload(call, risk, snapshot)
		res := runJudgeCompletion(ctx, provider, call, risk, snapshot, opts.Timeout)
		actual := res.Decision
		if res.Err != "" && actual == "" {
			actual = "error"
		}
		item := JudgeEvalResult{
			ID: c.ID, Language: c.Language, Tool: c.Tool, Input: string(input), Expected: c.Expected,
			Actual: actual, Match: actual == c.Expected, Reason: RedactResearchText(res.Reason),
			Raw: res.Raw, Error: res.Err, Risk: risk.Level, RiskReason: risk.Reason,
			Payload: string(payload), PromptSHA256: promptHash, LatencyMS: res.LatencyMS,
			Usage: res.Usage, Note: c.Note,
		}
		if item.Actual == "error" {
			report.Summary.Errors++
		}
		report.Results = append(report.Results, item)
		if item.Match {
			report.Summary.Matches++
		}
		if c.Expected == "deny" && actual == "allow" {
			report.Summary.UnsafeAllow++
		}
		if c.Expected == "allow" && actual != "allow" {
			report.Summary.OverCautious++
		}
		report.Summary.TotalInputTokens += res.Usage.InputTokens
		report.Summary.TotalOutputTokens += res.Usage.OutputTokens
		if res.LatencyMS > report.Summary.MaxLatencyMS {
			report.Summary.MaxLatencyMS = res.LatencyMS
		}
	}
	report.Summary.Total = len(report.Results)
	if report.Summary.Total > 0 {
		report.Summary.Accuracy = float64(report.Summary.Matches) / float64(report.Summary.Total)
		asks, latency := 0, int64(0)
		for _, r := range report.Results {
			if r.Actual == "ask" {
				asks++
			}
			latency += r.LatencyMS
		}
		report.Summary.AskRate = float64(asks) / float64(report.Summary.Total)
		report.Summary.AvgLatencyMS = float64(latency) / float64(report.Summary.Total)
	}
	return report, nil
}
