package agent

// Interactive PTY sessions (phase 3, ADR-0036). Each PTY belongs to one agent
// session, runs in the session workspace with the sanitized env + proxy/CA,
// enforces idle/wall timeouts, and is killed (whole process group) on close,
// session end, cancel or drain. open/send require approval; read/list are
// polling control tools and never count as new evidence.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/creack/pty"

	"cobble/internal/blackboard"
)

type ptyManager struct {
	engine   *Engine
	mu       sync.Mutex
	sessions map[string]*ptySession
}

type ptySession struct {
	id        string
	sessionID string
	command   string
	cwd       string
	cmd       *exec.Cmd
	f         *os.File

	mu         sync.Mutex
	buf        []byte
	cursor     int
	closed     bool
	closeNote  string
	maxOut     int
	createdAt  time.Time
	lastActive time.Time
	idle       time.Duration
	wall       time.Duration
}

func newPTYManager(e *Engine) *ptyManager {
	return &ptyManager{engine: e, sessions: map[string]*ptySession{}}
}

func (pm *ptyManager) open(sessionID, command, cwd string, settings PTYSettings) (*ptySession, error) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	count := 0
	for _, s := range pm.sessions {
		if s.sessionID == sessionID {
			count++
		}
	}
	if count >= settings.MaxSessions {
		return nil, fmt.Errorf("PTY session limit reached (%d) for this agent session; close one with shell_close", settings.MaxSessions)
	}
	b := pm.engine.broker
	sessionDir := b.sessionDir(sessionID)
	workspace := filepath.Join(sessionDir, "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		return nil, err
	}
	targetCwd := workspace
	if strings.TrimSpace(cwd) != "" {
		resolved, err := resolveSessionPath(sessionDir, workspace, cwd, false)
		if err != nil {
			return nil, err
		}
		if info, err := os.Stat(resolved); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("cwd is not a directory: %s", cwd)
		}
		if !withinRoot(workspace, resolved) {
			return nil, fmt.Errorf("cwd must be inside the session workspace: %s", cwd)
		}
		targetCwd = resolved
	}
	shell := strings.TrimSpace(settings.DefaultShell)
	if shell == "" {
		shell = "bash"
	}
	var cmd *exec.Cmd
	command = strings.TrimSpace(command)
	if command == "" {
		cmd = exec.Command(shell)
	} else {
		cmd = exec.Command(shell, "-c", command)
	}
	cmd.Dir = targetCwd
	cmd.Env = b.shellEnvFor(sessionID, sessionDir)
	f, err := pty.Start(cmd)
	if err != nil {
		return nil, fmt.Errorf("cannot start PTY: %w", err)
	}
	_ = pty.Setsize(f, &pty.Winsize{Rows: 40, Cols: 120})
	now := time.Now()
	s := &ptySession{
		id: "pty-" + newID("p"), sessionID: sessionID, command: command, cwd: targetCwd, cmd: cmd, f: f,
		maxOut: settings.MaxOutputBytes, createdAt: now, lastActive: now,
		idle: time.Duration(settings.IdleTimeoutSeconds) * time.Second,
		wall: time.Duration(settings.WallSeconds) * time.Second,
	}
	if s.maxOut <= 0 {
		s.maxOut = 262144
	}
	pm.sessions[s.id] = s
	go s.readLoop()
	go s.reapLoop(pm)
	return s, nil
}

func (s *ptySession) readLoop() {
	buf := make([]byte, 8192)
	for {
		n, err := s.f.Read(buf)
		if n > 0 {
			s.mu.Lock()
			s.buf = append(s.buf, buf[:n]...)
			if len(s.buf) > s.maxOut {
				drop := len(s.buf) - s.maxOut
				s.buf = append([]byte(nil), s.buf[drop:]...)
				s.cursor -= drop
				if s.cursor < 0 {
					s.cursor = 0
				}
			}
			s.lastActive = time.Now()
			s.mu.Unlock()
		}
		if err != nil {
			s.mu.Lock()
			s.closed = true
			if s.closeNote == "" {
				s.closeNote = "process exited"
			}
			s.mu.Unlock()
			return
		}
	}
}

func (s *ptySession) reapLoop(pm *ptyManager) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		s.mu.Lock()
		closed := s.closed
		idleExpired := s.idle > 0 && time.Since(s.lastActive) > s.idle
		wallExpired := s.wall > 0 && time.Since(s.createdAt) > s.wall
		s.mu.Unlock()
		if closed {
			return
		}
		if idleExpired || wallExpired {
			pm.close(s.sessionID, s.id)
			return
		}
	}
}

func (s *ptySession) kill() {
	s.mu.Lock()
	wasClosed := s.closed
	s.closed = true
	if s.closeNote == "" {
		s.closeNote = "closed"
	}
	cmd := s.cmd
	f := s.f
	s.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	if f != nil {
		_ = f.Close()
	}
	if !wasClosed {
		s.mu.Lock()
		s.lastActive = time.Now()
		s.mu.Unlock()
	}
}

func (pm *ptyManager) find(sessionID, id string) *ptySession {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	s := pm.sessions[id]
	if s == nil || s.sessionID != sessionID {
		return nil
	}
	return s
}

func (pm *ptyManager) close(sessionID, id string) *ptySession {
	pm.mu.Lock()
	s := pm.sessions[id]
	if s == nil || s.sessionID != sessionID {
		pm.mu.Unlock()
		return nil
	}
	delete(pm.sessions, id)
	pm.mu.Unlock()
	s.kill()
	return s
}

func (pm *ptyManager) closeSession(sessionID string) {
	pm.mu.Lock()
	var victims []*ptySession
	for id, s := range pm.sessions {
		if s.sessionID == sessionID {
			victims = append(victims, s)
			delete(pm.sessions, id)
		}
	}
	pm.mu.Unlock()
	for _, s := range victims {
		s.kill()
	}
}

func (pm *ptyManager) closeAll() {
	pm.mu.Lock()
	victims := pm.sessions
	pm.sessions = map[string]*ptySession{}
	pm.mu.Unlock()
	for _, s := range victims {
		s.kill()
	}
}

func (s *ptySession) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// waitForOutput waits up to wait for unread bytes and returns them.
func (s *ptySession) waitForOutput(wait time.Duration, maxChars int) (string, bool, bool) {
	deadline := time.Now().Add(wait)
	for {
		s.mu.Lock()
		available := len(s.buf) - s.cursor
		closed := s.closed
		if available > 0 || closed || time.Now().After(deadline) {
			data := ""
			if available > 0 {
				limit := maxChars
				if limit <= 0 || limit > available {
					limit = available
				}
				data = string(s.buf[s.cursor : s.cursor+limit])
				s.cursor += limit
				more := len(s.buf)-s.cursor > 0
				s.mu.Unlock()
				return data, closed, more
			}
			s.mu.Unlock()
			return "", closed, false
		}
		s.mu.Unlock()
		time.Sleep(40 * time.Millisecond)
	}
}

func (s *ptySession) write(data string) error {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return fmt.Errorf("PTY session is closed")
	}
	_, err := s.f.Write([]byte(data))
	if err == nil {
		s.mu.Lock()
		s.lastActive = time.Now()
		s.mu.Unlock()
	}
	return err
}

func (s *ptySession) info() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]any{
		"session_id": s.id, "command": s.command, "alive": !s.closed, "pending_bytes": len(s.buf) - s.cursor,
		"age_seconds": int(time.Since(s.createdAt).Seconds()), "note": s.closeNote,
	}
}

func (b *ToolBroker) executePTYTool(ctx context.Context, call ToolCall, run blackboard.AgentToolRun) (ToolOutcome, error) {
	fail := func(msg string) (ToolOutcome, error) {
		return ToolOutcome{Output: msg, IsError: true, ExitCode: -1}, nil
	}
	if b.engine == nil || b.engine.eco == nil || b.engine.eco.pty == nil {
		return fail("PTY manager is not configured")
	}
	pm := b.engine.eco.pty
	settings := b.ptySettings()
	switch call.ToolName {
	case "shell_open":
		var in struct {
			Command string `json:"command"`
			Cwd     string `json:"cwd"`
		}
		_ = json.Unmarshal(call.Input, &in)
		s, err := pm.open(call.SessionID, in.Command, in.Cwd, settings)
		if err != nil {
			return fail(err.Error())
		}
		b.event(call, "pty.opened", map[string]any{"pty_session_id": s.id, "command": in.Command, "cwd": in.Cwd})
		_ = b.board.AppendAgentAudit(call.SessionID, "pty", "pty.opened", s.id, mustJSON(map[string]any{"command": in.Command}))
		output := fmt.Sprintf("pty_session_id: %s\ncommand: %s\ncwd: %s\nUse shell_send to interact and shell_read/shell_close.\n", s.id, in.Command, relToSession(b.sessionDir(call.SessionID), s.cwd))
		// Include any immediate banner output.
		if data, _, _ := s.waitForOutput(300*time.Millisecond, 8192); data != "" {
			output += "initial_output:\n" + RedactResearchText(data) + "\n"
		}
		return ToolOutcome{Output: output, Status: "completed"}, nil
	case "shell_send":
		var in struct {
			SessionID string `json:"session_id"`
			Data      string `json:"data"`
			Newline   *bool  `json:"newline"`
			WaitMS    int    `json:"wait_ms"`
		}
		if err := json.Unmarshal(call.Input, &in); err != nil {
			return fail("invalid shell_send input: " + err.Error())
		}
		s := pm.find(call.SessionID, in.SessionID)
		if s == nil {
			return fail("PTY session not found in this agent session: " + in.SessionID)
		}
		payload := in.Data
		if in.Newline == nil || *in.Newline {
			payload += "\n"
		}
		if err := s.write(payload); err != nil {
			return fail(err.Error())
		}
		waitMs := in.WaitMS
		if waitMs <= 0 {
			waitMs = 400
		}
		if waitMs > 10000 {
			waitMs = 10000
		}
		data, closed, more := s.waitForOutput(time.Duration(waitMs)*time.Millisecond, settings.MaxOutputBytes)
		var sb strings.Builder
		fmt.Fprintf(&sb, "pty_session_id: %s\nclosed: %v\noutput:\n%s\n", s.id, closed, RedactResearchText(data))
		if more {
			sb.WriteString("more output pending; call shell_read to drain.\n")
		}
		return ToolOutcome{Output: truncateText(sb.String(), 300000), Status: "completed"}, nil
	case "shell_read":
		var in struct {
			SessionID string `json:"session_id"`
			WaitMS    int    `json:"wait_ms"`
			MaxChars  int    `json:"max_chars"`
		}
		if err := json.Unmarshal(call.Input, &in); err != nil {
			return fail("invalid shell_read input: " + err.Error())
		}
		s := pm.find(call.SessionID, in.SessionID)
		if s == nil {
			return fail("PTY session not found in this agent session: " + in.SessionID)
		}
		waitMs := in.WaitMS
		if waitMs < 0 {
			waitMs = 0
		}
		if waitMs > 10000 {
			waitMs = 10000
		}
		maxChars := in.MaxChars
		if maxChars <= 0 || maxChars > 262144 {
			maxChars = 65536
		}
		data, closed, more := s.waitForOutput(time.Duration(waitMs)*time.Millisecond, maxChars)
		var sb strings.Builder
		fmt.Fprintf(&sb, "pty_session_id: %s\nclosed: %v\n", s.id, closed)
		if data == "" {
			sb.WriteString("(no new output)\n")
		} else {
			fmt.Fprintf(&sb, "output:\n%s\n", RedactResearchText(data))
		}
		if more {
			sb.WriteString("more output pending.\n")
		}
		return ToolOutcome{Output: truncateText(sb.String(), 300000), Status: "completed"}, nil
	case "shell_close":
		var in struct {
			SessionID string `json:"session_id"`
		}
		_ = json.Unmarshal(call.Input, &in)
		s := pm.find(call.SessionID, in.SessionID)
		if s == nil {
			return fail("PTY session not found in this agent session: " + in.SessionID)
		}
		data, _, _ := s.waitForOutput(0, settings.MaxOutputBytes)
		pm.close(call.SessionID, s.id)
		_ = b.board.AppendAgentAudit(call.SessionID, "pty", "pty.closed", s.id, "{}")
		b.event(call, "pty.closed", map[string]any{"pty_session_id": s.id})
		return ToolOutcome{Output: "closed " + s.id + "\nfinal_output:\n" + RedactResearchText(data), Status: "completed"}, nil
	case "shell_list":
		pm.mu.Lock()
		var infos []map[string]any
		for _, s := range pm.sessions {
			if s.sessionID == call.SessionID {
				infos = append(infos, s.info())
			}
		}
		pm.mu.Unlock()
		if len(infos) == 0 {
			return ToolOutcome{Output: "(no open PTY sessions)", Status: "completed"}, nil
		}
		data, _ := json.MarshalIndent(infos, "", "  ")
		return ToolOutcome{Output: string(data), Status: "completed"}, nil
	}
	return fail("unknown PTY tool")
}

func ptyTextSafe(data string) string {
	if !utf8.ValidString(data) {
		return strings.ToValidUTF8(data, "�")
	}
	return data
}
