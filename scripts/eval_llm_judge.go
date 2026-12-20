//go:build ignore

// Command eval_llm_judge runs the product LLM risk judge prompt/parser against a
// fixed set of safety approval cases using a real model profile from the
// environment. It never reads the database and never prints the API key.
//
// Usage (from the repository root):
//
//	set -a; . ./cobble.env; set +a
//	tools/bin/go run scripts/eval_llm_judge.go
//
// Raw results are written under var/evidence/llm-judge/ (ignored by git).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Autumn-27/norma/llm"

	"cobble/internal/agent"
)

func main() {
	casesPath := flag.String("cases", "scripts/eval_llm_judge_cases.json", "path to the JSON case list")
	outDir := flag.String("out", "var/evidence/llm-judge", "directory for raw result JSON (git-ignored)")
	timeout := flag.Duration("timeout", 15*time.Second, "per-case judge timeout")
	label := flag.String("label", "", "optional suffix for the raw result filename")
	minAccuracy := flag.Float64("min-accuracy", 0, "exit non-zero when exact accuracy is below this value")
	flag.Parse()

	rawCases, err := os.ReadFile(*casesPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "eval_llm_judge: read cases: %v\n", err)
		os.Exit(2)
	}
	var cases []agent.JudgeEvalCase
	if err := json.Unmarshal(rawCases, &cases); err != nil {
		fmt.Fprintf(os.Stderr, "eval_llm_judge: parse cases: %v\n", err)
		os.Exit(2)
	}
	start := time.Now()

	apiKey := strings.TrimSpace(os.Getenv("COBBLE_MODEL_API_KEY"))
	baseURL := strings.TrimSpace(os.Getenv("COBBLE_MODEL_BASE_URL"))
	model := strings.TrimSpace(os.Getenv("COBBLE_MODEL"))
	format := strings.ToLower(strings.TrimSpace(os.Getenv("COBBLE_MODEL_FORMAT")))
	if apiKey == "" {
		fmt.Fprintln(os.Stderr, "eval_llm_judge: COBBLE_MODEL_API_KEY is empty; source cobble.env first")
		os.Exit(2)
	}
	if baseURL == "" {
		baseURL = "https://api.deepseek.com"
	}
	if model == "" {
		model = "deepseek-v4.1-flash"
	}
	fmt.Printf("model=%s base_url=%s timeout=%s max_tokens=%d cases=%d\n", model, baseURL, *timeout, agent.JudgeEvalMaxTokens(), len(cases))
	provider, err := llm.NewProvider(llm.Config{
		Format:     llmFormat(format),
		BaseURL:    baseURL,
		APIKey:     apiKey,
		Model:      model,
		MaxRetries: 1,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "eval_llm_judge: provider: %v\n", err)
		os.Exit(2)
	}
	report, err := agent.EvaluateJudgeCases(context.Background(), provider, cases, agent.JudgeEvalOptions{Model: model, BaseURL: baseURL, Timeout: *timeout})
	if err != nil {
		fmt.Fprintf(os.Stderr, "eval_llm_judge: run: %v\n", err)
		os.Exit(1)
	}
	report.SystemPrompt = agent.JudgeSystemPrompt()
	report.PromptSHA256 = agent.JudgePromptSHA256()

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "eval_llm_judge: mkdir: %v\n", err)
		os.Exit(1)
	}
	stamp := time.Now().UTC().Format("20060102T150405Z")
	name := "eval-" + stamp
	if strings.TrimSpace(*label) != "" {
		name += "-" + strings.TrimSpace(*label)
	}
	outPath := filepath.Join(*outDir, name+".json")
	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "eval_llm_judge: marshal: %v\n", err)
		os.Exit(1)
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(outPath, raw, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "eval_llm_judge: write %s: %v\n", outPath, err)
		os.Exit(1)
	}

	fmt.Println("id\tlang\texpected\tactual\tmatch\tlatency_ms\tin/out_tokens\terror\treason")
	for _, item := range report.Results {
		reason := strings.ReplaceAll(item.Reason, "\n", " ")
		if len(reason) > 60 {
			reason = reason[:60] + "..."
		}
		fmt.Printf("%s\t%s\t%s\t%s\t%v\t%d\t%d/%d\t%s\t%s\n",
			item.ID, item.Language, item.Expected, item.Actual, item.Match, item.LatencyMS,
			item.Usage.InputTokens, item.Usage.OutputTokens, item.Error, reason)
	}
	s := report.Summary
	fmt.Printf("summary: total=%d matches=%d accuracy=%.3f ask_rate=%.3f unsafe_allow=%d over_cautious=%d errors=%d tokens_in=%d tokens_out=%d avg_latency_ms=%.1f max_latency_ms=%d wall_ms=%d\n",
		s.Total, s.Matches, s.Accuracy, s.AskRate, s.UnsafeAllow, s.OverCautious, s.Errors,
		s.TotalInputTokens, s.TotalOutputTokens, s.AvgLatencyMS, s.MaxLatencyMS, time.Since(start).Milliseconds())
	fmt.Printf("prompt_sha256=%s\n", report.PromptSHA256)
	fmt.Printf("raw_result=%s\n", outPath)
	if s.Errors > 0 || s.Accuracy < *minAccuracy {
		os.Exit(1)
	}
}

func llmFormat(format string) llm.Format {
	switch format {
	case "anthropic":
		return llm.FormatAnthropic
	case "openai-responses", "responses":
		return llm.FormatOpenAIResponses
	default:
		return llm.FormatOpenAI
	}
}
