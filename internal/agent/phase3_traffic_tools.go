package agent

// traffic_search / traffic_get / traffic_blob executors. Queries read only the
// core-owned traffic store and are scoped to the current session by default.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"cobble/internal/blackboard"
)

func (b *ToolBroker) executeTrafficTool(ctx context.Context, call ToolCall, run blackboard.AgentToolRun) (ToolOutcome, error) {
	fail := func(msg string) (ToolOutcome, error) {
		return ToolOutcome{Output: msg, IsError: true, ExitCode: -1}, nil
	}
	sessionID, rootID := call.SessionID, call.SessionID
	if sess, ok, err := b.board.GetAgentSession(call.SessionID); err == nil && ok {
		if sess.RootSessionID != "" {
			rootID = sess.RootSessionID
		}
	}
	switch call.ToolName {
	case "traffic_search":
		var in struct {
			Host   string `json:"host"`
			Query  string `json:"query"`
			Scope  string `json:"scope"`
			Method string `json:"method"`
			Status int    `json:"status"`
			Limit  int    `json:"limit"`
			Offset int    `json:"offset"`
		}
		if err := json.Unmarshal(call.Input, &in); err != nil {
			return fail("invalid traffic_search input: " + err.Error())
		}
		scope, _, _ := parseTrafficScope(in.Scope, sessionID, rootID)
		if scope == "" {
			return fail("scope must be session, root or global")
		}
		entries, total, err := b.board.SearchAgentTraffic(blackboard.AgentTrafficFilter{
			SessionID: sessionID, RootSessionID: rootID, Scope: scope, Host: in.Host, Query: in.Query,
			Method: in.Method, Status: in.Status, Limit: in.Limit, Offset: in.Offset,
		})
		if err != nil {
			return fail("traffic search failed: " + err.Error())
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "scope: %s (session_id=%s)\n", scope, sessionID)
		fmt.Fprintf(&sb, "total: %d, returned: %d, offset: %d\n", total, len(entries), in.Offset)
		if len(entries) == 0 {
			sb.WriteString("(no recorded exchanges match; traffic capture may be disabled or no traffic captured yet)\n")
			return ToolOutcome{Output: sb.String(), Status: "completed"}, nil
		}
		for _, e := range entries {
			fmt.Fprintf(&sb, "#%d %s %s %d %s%s req=%dB resp=%dB dur=%dms session=%s",
				e.ID, e.Method, e.Host, e.Status, e.Scheme, truncateText(e.Path, 120), e.ReqBytes, e.RespBytes, e.DurationMS, shortSession(e.SessionID))
			if e.ContentType != "" {
				fmt.Fprintf(&sb, " type=%s", truncateText(e.ContentType, 60))
			}
			if e.Error != "" {
				fmt.Fprintf(&sb, " error=%s", truncateText(e.Error, 100))
			}
			sb.WriteString("\n")
			if preview := strings.TrimSpace(e.RespPreview); preview != "" {
				fmt.Fprintf(&sb, "   preview: %s\n", truncateText(strings.ReplaceAll(preview, "\n", " "), 180))
			}
		}
		sb.WriteString("use traffic_get id=<id> to read headers/body; traffic_blob sha256=<sha> for large bodies.")
		return ToolOutcome{Output: truncateText(sb.String(), 60000), Status: "completed"}, nil

	case "traffic_get":
		var in struct {
			ID           int64  `json:"id"`
			Scope        string `json:"scope"`
			MaxBodyChars int    `json:"max_body_chars"`
		}
		if err := json.Unmarshal(call.Input, &in); err != nil {
			return fail("invalid traffic_get input: " + err.Error())
		}
		if in.ID <= 0 {
			return fail("id is required")
		}
		scope, _, _ := parseTrafficScope(in.Scope, sessionID, rootID)
		if scope == "" {
			return fail("scope must be session, root or global")
		}
		e, ok, err := b.board.GetAgentTraffic(in.ID)
		if err != nil {
			return fail("traffic read failed: " + err.Error())
		}
		if !ok {
			return fail(fmt.Sprintf("traffic entry #%d not found", in.ID))
		}
		if !trafficEntryInScope(e, scope, sessionID, rootID) {
			return ToolOutcome{Output: fmt.Sprintf("traffic entry #%d is outside the current %s scope (pass scope=root or scope=global explicitly to read it)", in.ID, scope), IsError: true, ExitCode: -1, Status: "denied"}, nil
		}
		maxChars := in.MaxBodyChars
		if maxChars <= 0 {
			maxChars = 8000
		}
		if maxChars > 65536 {
			maxChars = 65536
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "id: %d\nurl: %s\nmethod: %s\nstatus: %d\nhost: %s:%s\nscheme: %s\nsession: %s\ncreated_at: %d\nduration_ms: %d\nreq_bytes: %d\nresp_bytes: %d\ncontent_type: %s\nredacted: %v\n",
			e.ID, e.URL, e.Method, e.Status, e.Host, e.Port, e.Scheme, e.SessionID, e.CreatedAt, e.DurationMS, e.ReqBytes, e.RespBytes, e.ContentType, e.Redacted)
		if e.Error != "" {
			fmt.Fprintf(&sb, "error: %s\n", e.Error)
		}
		fmt.Fprintf(&sb, "request_headers: %s\n", truncateText(e.ReqHeadersJSON, 4000))
		fmt.Fprintf(&sb, "response_headers: %s\n", truncateText(e.RespHeadersJSON, 4000))
		writeTrafficBody(&sb, "request_body", e.ReqBodySHA256, e.ReqBodyText, e.ReqBytes, maxChars)
		writeTrafficBody(&sb, "response_body", e.RespBodySHA256, e.RespBodyText, e.RespBytes, maxChars)
		return ToolOutcome{Output: truncateText(sb.String(), 80000), Status: "completed"}, nil

	case "traffic_blob":
		var in struct {
			SHA256 string `json:"sha256"`
			Offset int    `json:"offset"`
			Length int    `json:"length"`
		}
		if err := json.Unmarshal(call.Input, &in); err != nil {
			return fail("invalid traffic_blob input: " + err.Error())
		}
		sha := strings.ToLower(strings.TrimSpace(in.SHA256))
		if len(sha) != 64 {
			return fail("sha256 must be a 64-char hex digest")
		}
		scope, _, _ := parseTrafficScope("session", sessionID, rootID)
		ok, err := b.board.TrafficBlobInScope(scope, sessionID, rootID, sha)
		if err != nil {
			return fail("traffic blob scope check failed: " + err.Error())
		}
		if !ok {
			return ToolOutcome{Output: "blob " + sha + " is not referenced by any traffic entry in this session scope (use traffic_search/traffic_get first); reading other sessions' blobs is refused", IsError: true, ExitCode: -1, Status: "denied"}, nil
		}
		data, found, truncated, err := b.board.GetAgentTrafficBlob(sha)
		if err != nil {
			return fail("traffic blob read failed: " + err.Error())
		}
		if !found {
			return fail("traffic blob " + sha + " not found (it may have been purged by retention/quota policy)")
		}
		offset := in.Offset
		if offset < 0 {
			offset = 0
		}
		if offset > len(data) {
			offset = len(data)
		}
		length := in.Length
		if length <= 0 {
			length = 65536
		}
		if length > 1<<20 {
			length = 1 << 20
		}
		end := offset + length
		if end > len(data) {
			end = len(data)
		}
		chunk := data[offset:end]
		var sb strings.Builder
		fmt.Fprintf(&sb, "sha256: %s\ntotal_bytes: %d\noffset: %d\nreturned_bytes: %d\nstored_truncated: %v\n", sha, len(data), offset, len(chunk), truncated)
		if end < len(data) || (truncated && end >= len(data)) {
			fmt.Fprintf(&sb, "next_offset: %d\n", end)
		}
		if utf8.Valid(chunk) && !strings.ContainsRune(string(chunk), 0) {
			fmt.Fprintf(&sb, "encoding: text\ncontent:\n%s\n", string(chunk))
		} else {
			fmt.Fprintf(&sb, "encoding: base64\ncontent:\n%s\n", base64.StdEncoding.EncodeToString(chunk))
		}
		return ToolOutcome{Output: truncateText(sb.String(), 1<<20), Status: "completed"}, nil
	}
	return fail("unknown traffic tool")
}

func shortSession(id string) string {
	if len(id) > 12 {
		return id[:12] + "…"
	}
	if id == "" {
		return "(global)"
	}
	return id
}

func trafficEntryInScope(e blackboard.AgentTrafficEntry, scope, sessionID, rootID string) bool {
	switch scope {
	case "global":
		return true
	case "root":
		return e.RootSessionID == rootID || e.SessionID == sessionID || (e.RootSessionID == "" && e.SessionID == rootID)
	default:
		return e.SessionID == sessionID
	}
}

func writeTrafficBody(sb *strings.Builder, label, sha, bodyText string, bodyBytes int64, maxChars int) {
	if bodyBytes == 0 && sha == "" && bodyText == "" {
		fmt.Fprintf(sb, "%s: (empty)\n", label)
		return
	}
	text := bodyText
	if len(text) > maxChars {
		text = text[:maxChars] + "\n…[truncated]"
	}
	fmt.Fprintf(sb, "%s (bytes=%d", label, bodyBytes)
	if sha != "" {
		fmt.Fprintf(sb, ", @blob sha256=%s", sha)
	}
	sb.WriteString("):\n")
	if text != "" {
		sb.WriteString(text)
		sb.WriteString("\n")
	} else if sha != "" {
		fmt.Fprintf(sb, "(binary or not stored inline; use traffic_blob sha256=%s offset=0 length=65536)\n", sha)
	}
	if sha != "" && int64(len(text)) > int64(maxChars) {
		fmt.Fprintf(sb, "hint: full body @blob sha256=%s\n", sha)
	}
}
