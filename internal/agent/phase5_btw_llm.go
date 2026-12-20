package agent

import "github.com/Autumn-27/norma/llm"

type llmCompletionRequest = llm.CompletionRequest

func newNoToolCompletionRequest(system, user string) llm.CompletionRequest {
	return llm.CompletionRequest{System: []string{system}, Messages: []llm.Message{llm.UserText(user)}}
}
