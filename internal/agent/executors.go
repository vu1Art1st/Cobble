package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

const fileOutputLimit = 30000

// ---- path safety ----

func withinRoot(root, target string) bool {
	cleanRoot := filepath.Clean(root)
	cleanTarget := filepath.Clean(target)
	if cleanTarget == cleanRoot {
		return true
	}
	return strings.HasPrefix(cleanTarget, cleanRoot+string(os.PathSeparator))
}

// resolveSessionPath maps a model-supplied path onto the session tree and
// refuses any escape, including symlink traversal. write=true additionally
// restricts writes to the session workspace (uploads/artifacts/evidence and the
// transcript stay read-only to the agent).
func resolveSessionPath(sessionDir, workspaceDir, userPath string, write bool) (string, error) {
	userPath = strings.TrimSpace(userPath)
	if userPath == "" {
		userPath = "."
	}
	var target string
	if filepath.IsAbs(userPath) {
		target = filepath.Clean(userPath)
	} else {
		target = filepath.Join(sessionDir, userPath)
	}
	if !withinRoot(sessionDir, target) {
		return "", fmt.Errorf("path escapes session directory: %s", userPath)
	}
	resolved := target
	if write {
		if !withinRoot(workspaceDir, target) {
			return "", fmt.Errorf("write is restricted to the session workspace: %s", userPath)
		}
		// Evaluate the parent so a symlinked directory cannot redirect the write.
		parent := filepath.Dir(target)
		for {
			if _, err := os.Lstat(parent); err == nil {
				realParent, err := filepath.EvalSymlinks(parent)
				if err != nil {
					return "", fmt.Errorf("cannot resolve %s: %w", userPath, err)
				}
				if !withinRoot(workspaceDir, realParent) {
					return "", fmt.Errorf("path escapes session workspace via symlink: %s", userPath)
				}
				break
			}
			next := filepath.Dir(parent)
			if next == parent {
				break
			}
			parent = next
		}
	} else {
		if _, err := os.Lstat(target); err == nil {
			real, err := filepath.EvalSymlinks(target)
			if err != nil {
				return "", fmt.Errorf("cannot resolve %s: %w", userPath, err)
			}
			if !withinRoot(sessionDir, real) {
				return "", fmt.Errorf("path escapes session directory via symlink: %s", userPath)
			}
			resolved = real
		}
	}
	return resolved, nil
}

func relToSession(sessionDir, abs string) string {
	if rel, err := filepath.Rel(sessionDir, abs); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return abs
}

func isBinaryBytes(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	if !utf8.Valid(data) {
		return true
	}
	if strings.IndexByte(string(data), 0) >= 0 {
		return true
	}
	return false
}

// ---- file tool execution ----

func executeFileTool(name string, input json.RawMessage, sessionDir, workspaceDir string) (ToolOutcome, error) {
	return executeFileToolRoots(name, input, sessionDir, workspaceDir, nil)
}

// resolveSessionPathRoots extends resolveSessionPath with read-only ancestor
// roots: a delegated child may read its ancestors'/root session's files but can
// never write there. Paths are matched against absolute targets or the child's
// own session tree; symlink escapes are validated against the matching root.
func resolveSessionPathRoots(sessionDir, workspaceDir, userPath string, write bool, readRoots []string) (string, error) {
	if write || len(readRoots) == 0 {
		return resolveSessionPath(sessionDir, workspaceDir, userPath, write)
	}
	userPath = strings.TrimSpace(userPath)
	if userPath == "" {
		userPath = "."
	}
	if !filepath.IsAbs(userPath) {
		return resolveSessionPath(sessionDir, workspaceDir, userPath, false)
	}
	target := filepath.Clean(userPath)
	if withinRoot(sessionDir, target) {
		return resolveSessionPath(sessionDir, workspaceDir, userPath, false)
	}
	for _, root := range readRoots {
		if !withinRoot(root, target) {
			continue
		}
		real, err := filepath.EvalSymlinks(target)
		if err != nil {
			return "", fmt.Errorf("cannot resolve %s: %w", userPath, err)
		}
		realRoot, rerr := filepath.EvalSymlinks(root)
		if rerr != nil || !withinRoot(realRoot, real) {
			return "", fmt.Errorf("path escapes read-only ancestor directory via symlink: %s", userPath)
		}
		return real, nil
	}
	return "", fmt.Errorf("path escapes session directory: %s", userPath)
}

func executeFileToolRoots(name string, input json.RawMessage, sessionDir, workspaceDir string, readRoots []string) (ToolOutcome, error) {
	fail := func(msg string) (ToolOutcome, error) {
		return ToolOutcome{Output: msg, IsError: true, ExitCode: -1}, nil
	}
	switch name {
	case "Read":
		var in struct {
			FilePath string `json:"file_path"`
			Offset   int    `json:"offset"`
			Limit    int    `json:"limit"`
		}
		if err := json.Unmarshal(input, &in); err != nil {
			return fail("invalid Read input: " + err.Error())
		}
		if strings.TrimSpace(in.FilePath) == "" {
			return fail("file_path is required")
		}
		path, err := resolveSessionPathRoots(sessionDir, workspaceDir, in.FilePath, false, readRoots)
		if err != nil {
			return fail(err.Error())
		}
		info, err := os.Stat(path)
		if err != nil {
			return fail("cannot read " + in.FilePath + ": " + err.Error())
		}
		if info.IsDir() {
			return fail(in.FilePath + " is a directory; use LS or Glob")
		}
		if info.Size() > 4<<20 {
			return fail(fmt.Sprintf("%s is too large (%d bytes); use Shell with head/tail or a script", in.FilePath, info.Size()))
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fail("cannot read " + in.FilePath + ": " + err.Error())
		}
		if isBinaryBytes(data) {
			return ToolOutcome{Output: fmt.Sprintf("[binary file %s: %d bytes, sha256=%s]", relToSession(sessionDir, path), len(data), sha256HexBytes(data))}, nil
		}
		lines := strings.Split(string(data), "\n")
		start := 0
		if in.Offset > 0 {
			start = in.Offset - 1
		}
		if start > len(lines) {
			start = len(lines)
		}
		limit := in.Limit
		if limit <= 0 {
			limit = 2000
		}
		end := start + limit
		if end > len(lines) {
			end = len(lines)
		}
		var sb strings.Builder
		for i := start; i < end; i++ {
			line := lines[i]
			if len(line) > 2000 {
				line = line[:2000] + "… [line truncated]"
			}
			fmt.Fprintf(&sb, "%6d\t%s\n", i+1, line)
		}
		out := sb.String()
		if out == "" {
			if len(data) == 0 {
				out = "(empty file)"
			} else {
				out = "(no lines in requested range)"
			}
		}
		return ToolOutcome{Output: truncateText(out, fileOutputLimit)}, nil

	case "Write":
		var in struct {
			FilePath string `json:"file_path"`
			Content  string `json:"content"`
		}
		if err := json.Unmarshal(input, &in); err != nil {
			return fail("invalid Write input: " + err.Error())
		}
		if strings.TrimSpace(in.FilePath) == "" {
			return fail("file_path is required")
		}
		if len(in.Content) > 4<<20 {
			return fail("content too large (>4MiB)")
		}
		path, err := resolveSessionPath(sessionDir, workspaceDir, in.FilePath, true)
		if err != nil {
			return fail(err.Error())
		}
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return fail(in.FilePath + " is a directory")
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fail("mkdir failed: " + err.Error())
		}
		if err := os.WriteFile(path, []byte(in.Content), 0o644); err != nil {
			return fail("write failed: " + err.Error())
		}
		return ToolOutcome{Output: fmt.Sprintf("wrote %d bytes to %s", len(in.Content), relToSession(sessionDir, path))}, nil

	case "Edit", "MultiEdit":
		var in struct {
			FilePath   string `json:"file_path"`
			OldString  string `json:"old_string"`
			NewString  string `json:"new_string"`
			ReplaceAll bool   `json:"replace_all"`
			Edits      []struct {
				OldString  string `json:"old_string"`
				NewString  string `json:"new_string"`
				ReplaceAll bool   `json:"replace_all"`
			} `json:"edits"`
		}
		if err := json.Unmarshal(input, &in); err != nil {
			return fail("invalid " + name + " input: " + err.Error())
		}
		if strings.TrimSpace(in.FilePath) == "" {
			return fail("file_path is required")
		}
		path, err := resolveSessionPath(sessionDir, workspaceDir, in.FilePath, true)
		if err != nil {
			return fail(err.Error())
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fail("cannot read " + in.FilePath + ": " + err.Error())
		}
		if isBinaryBytes(data) {
			return fail("refusing to edit binary file " + in.FilePath)
		}
		text := string(data)
		edits := in.Edits
		if name == "Edit" {
			edits = append(edits, struct {
				OldString  string `json:"old_string"`
				NewString  string `json:"new_string"`
				ReplaceAll bool   `json:"replace_all"`
			}{OldString: in.OldString, NewString: in.NewString, ReplaceAll: in.ReplaceAll})
		}
		if len(edits) == 0 {
			return fail("no edits provided")
		}
		for idx, edit := range edits {
			if edit.OldString == "" {
				return fail(fmt.Sprintf("edit %d: old_string must not be empty", idx+1))
			}
			count := strings.Count(text, edit.OldString)
			if count == 0 {
				return fail(fmt.Sprintf("edit %d: old_string not found in %s", idx+1, in.FilePath))
			}
			if count > 1 && !edit.ReplaceAll {
				return fail(fmt.Sprintf("edit %d: old_string appears %d times; pass replace_all=true or make it unique", idx+1, count))
			}
			if edit.ReplaceAll {
				text = strings.ReplaceAll(text, edit.OldString, edit.NewString)
			} else {
				text = strings.Replace(text, edit.OldString, edit.NewString, 1)
			}
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			return fail("write failed: " + err.Error())
		}
		return ToolOutcome{Output: fmt.Sprintf("applied %d edit(s) to %s (%d bytes)", len(edits), relToSession(sessionDir, path), len(text))}, nil

	case "LS":
		var in struct {
			Path string `json:"path"`
		}
		if len(input) > 0 {
			_ = json.Unmarshal(input, &in)
		}
		path, err := resolveSessionPathRoots(sessionDir, workspaceDir, in.Path, false, readRoots)
		if err != nil {
			return fail(err.Error())
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return fail("cannot list " + in.Path + ": " + err.Error())
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		var sb strings.Builder
		for i, entry := range entries {
			if i >= 500 {
				fmt.Fprintf(&sb, "... (%d more entries)\n", len(entries)-500)
				break
			}
			info, _ := entry.Info()
			if entry.IsDir() {
				fmt.Fprintf(&sb, "%s/\n", entry.Name())
			} else if info != nil {
				fmt.Fprintf(&sb, "%s\t%d bytes\n", entry.Name(), info.Size())
			} else {
				fmt.Fprintf(&sb, "%s\n", entry.Name())
			}
		}
		if sb.Len() == 0 {
			return ToolOutcome{Output: "(empty directory)"}, nil
		}
		return ToolOutcome{Output: truncateText(sb.String(), fileOutputLimit)}, nil

	case "Glob":
		var in struct {
			Pattern string `json:"pattern"`
			Path    string `json:"path"`
		}
		if err := json.Unmarshal(input, &in); err != nil {
			return fail("invalid Glob input: " + err.Error())
		}
		if strings.TrimSpace(in.Pattern) == "" {
			return fail("pattern is required")
		}
		base, err := resolveSessionPathRoots(sessionDir, workspaceDir, in.Path, false, readRoots)
		if err != nil {
			return fail(err.Error())
		}
		re, err := globRegexp(in.Pattern)
		if err != nil {
			return fail("invalid glob pattern: " + err.Error())
		}
		var matches []string
		walkErr := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(base, p)
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if re.MatchString(rel) {
				matches = append(matches, rel)
				if len(matches) >= 500 {
					return fs.SkipAll
				}
			}
			return nil
		})
		if walkErr != nil {
			return fail("glob failed: " + walkErr.Error())
		}
		sort.Strings(matches)
		if len(matches) == 0 {
			return ToolOutcome{Output: "(no matches)"}, nil
		}
		return ToolOutcome{Output: truncateText(strings.Join(matches, "\n"), fileOutputLimit)}, nil

	case "Grep":
		var in struct {
			Pattern string `json:"pattern"`
			Path    string `json:"path"`
			Glob    string `json:"glob"`
			Max     int    `json:"max_results"`
		}
		if err := json.Unmarshal(input, &in); err != nil {
			return fail("invalid Grep input: " + err.Error())
		}
		if in.Pattern == "" {
			return fail("pattern is required")
		}
		re, err := regexp.Compile(in.Pattern)
		if err != nil {
			return fail("invalid regex: " + err.Error())
		}
		base, err := resolveSessionPathRoots(sessionDir, workspaceDir, in.Path, false, readRoots)
		if err != nil {
			return fail(err.Error())
		}
		maxMatches := in.Max
		if maxMatches <= 0 || maxMatches > 1000 {
			maxMatches = 200
		}
		var globRe *regexp.Regexp
		if in.Glob != "" {
			globRe, err = globRegexp(in.Glob)
			if err != nil {
				return fail("invalid glob: " + err.Error())
			}
		}
		searchFile := func(path string, rel string) []string {
			info, err := os.Stat(path)
			if err != nil || info.IsDir() || info.Size() > 2<<20 {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil || isBinaryBytes(data) {
				return nil
			}
			var out []string
			for i, line := range strings.Split(string(data), "\n") {
				if len(line) > 600 {
					line = line[:600]
				}
				if re.MatchString(line) {
					out = append(out, fmt.Sprintf("%s:%d: %s", rel, i+1, strings.TrimSpace(line)))
				}
			}
			return out
		}
		var results []string
		info, statErr := os.Stat(base)
		if statErr != nil {
			return fail("cannot access " + in.Path + ": " + statErr.Error())
		}
		if info.IsDir() {
			_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if d.IsDir() {
					if d.Name() == ".git" || d.Name() == "node_modules" {
						return filepath.SkipDir
					}
					return nil
				}
				rel, _ := filepath.Rel(base, p)
				rel = filepath.ToSlash(rel)
				if globRe != nil && !globRe.MatchString(rel) {
					return nil
				}
				results = append(results, searchFile(p, rel)...)
				if len(results) >= maxMatches {
					return fs.SkipAll
				}
				return nil
			})
		} else {
			results = append(results, searchFile(base, relToSession(sessionDir, base))...)
		}
		if len(results) > maxMatches {
			results = results[:maxMatches]
			results = append(results, fmt.Sprintf("... (truncated to %d matches)", maxMatches))
		}
		if len(results) == 0 {
			return ToolOutcome{Output: "(no matches)"}, nil
		}
		return ToolOutcome{Output: truncateText(strings.Join(results, "\n"), fileOutputLimit)}, nil
	}
	return fail("unknown file tool " + name)
}

// globRegexp translates a shell-style glob (supporting **) into a regexp that
// matches slash-separated relative paths.
func globRegexp(pattern string) (*regexp.Regexp, error) {
	pattern = filepath.ToSlash(pattern)
	var sb strings.Builder
	sb.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch c {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				if i+2 < len(pattern) && pattern[i+2] == '/' {
					sb.WriteString("(?:.*/)?")
					i += 2
				} else {
					sb.WriteString(".*")
					i++
				}
			} else {
				sb.WriteString("[^/]*")
			}
		case '?':
			sb.WriteString("[^/]")
		case '.', '+', '(', ')', '|', '^', '$', '{', '}', '[', ']', '\\':
			sb.WriteByte('\\')
			sb.WriteByte(c)
		default:
			sb.WriteByte(c)
		}
	}
	sb.WriteString("$")
	return regexp.Compile(sb.String())
}

// ---- governed Shell ----

var dangerousShellPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\brm\s+(-[a-zA-Z]*\s+)*-[a-zA-Z]*[rf][a-zA-Z]*\s+(-[a-zA-Z]+\s+)*/(\s|$)`),
	regexp.MustCompile(`:\s*\(\s*\)\s*\{\s*:\s*\|\s*:\s*&\s*\}\s*;`),
	regexp.MustCompile(`\bmkfs\.\w+\s+/dev/`),
	regexp.MustCompile(`\bdd\b[^\n]*\bof=/dev/(sd|nvme|hd|vd)`),
	regexp.MustCompile(`\b(shutdown|reboot|poweroff|halt)\b`),
	regexp.MustCompile(`\b(chmod|chown)\s+-R\s+[0-7]*\s+/(\s|$)`),
}

type limitedBuffer struct {
	buf       []byte
	limit     int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if len(l.buf) < l.limit {
		remain := l.limit - len(l.buf)
		if len(p) <= remain {
			l.buf = append(l.buf, p...)
		} else {
			l.buf = append(l.buf, p[:remain]...)
			l.truncated = true
		}
	} else if len(p) > 0 {
		l.truncated = true
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string { return string(l.buf) }

func shellEnv(cfg Config, sessionDir string) []string {
	return shellEnvWith(cfg, sessionDir, cfg.Proxy, cfg.CACert)
}

// shellEnvFor resolves the effective proxy/CA (core egress/traffic proxy when
// running) for one agent session.
func (b *ToolBroker) shellEnvFor(sessionID, sessionDir string) []string {
	proxy, ca := b.effectiveProxyCA(sessionID)
	return shellEnvWith(b.cfg, sessionDir, proxy, ca)
}

func shellEnvWith(cfg Config, sessionDir, proxy, caCert string) []string {
	keep := map[string]bool{"PATH": true, "LANG": true, "LC_ALL": true, "TERM": true, "USER": true, "LOGNAME": true, "SHELL": true}
	envMap := map[string]string{}
	for _, entry := range os.Environ() {
		if i := strings.IndexByte(entry, '='); i > 0 {
			k, v := entry[:i], entry[i+1:]
			if keep[k] {
				envMap[k] = v
			}
		}
	}
	path := envMap["PATH"]
	if path == "" {
		path = "/usr/local/bin:/usr/bin:/bin"
	}
	if cfg.RepoRoot != "" {
		path = filepath.Join(cfg.RepoRoot, "tools", "bin") + string(os.PathListSeparator) + path
	}
	envMap["PATH"] = path
	home := filepath.Join(sessionDir, "home")
	tmp := filepath.Join(sessionDir, "tmp")
	_ = os.MkdirAll(home, 0o755)
	_ = os.MkdirAll(tmp, 0o755)
	envMap["HOME"] = home
	envMap["TMPDIR"] = tmp
	envMap["COBBLE_SESSION_DIR"] = sessionDir
	envMap["COBBLE_WORKSPACE"] = filepath.Join(sessionDir, "workspace")
	if proxy != "" {
		envMap["HTTP_PROXY"] = proxy
		envMap["HTTPS_PROXY"] = proxy
		envMap["http_proxy"] = proxy
		envMap["https_proxy"] = proxy
		envMap["ALL_PROXY"] = proxy
		envMap["all_proxy"] = proxy
	}
	if caCert != "" {
		envMap["SSL_CERT_FILE"] = caCert
		envMap["REQUESTS_CA_BUNDLE"] = caCert
		envMap["CURL_CA_BUNDLE"] = caCert
		envMap["NODE_EXTRA_CA_CERTS"] = caCert
		envMap["GIT_SSL_CAINFO"] = caCert
	}
	keys := make([]string, 0, len(envMap))
	for k := range envMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+envMap[k])
	}
	return out
}

func (b *ToolBroker) executeShell(ctx context.Context, call ToolCall, sessionDir string) (ToolOutcome, error) {
	var in struct {
		Command   string `json:"command"`
		TimeoutMS int    `json:"timeout_ms"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return ToolOutcome{Output: "invalid Shell input: " + err.Error(), IsError: true, ExitCode: -1}, nil
	}
	command := strings.TrimSpace(in.Command)
	if command == "" {
		return ToolOutcome{Output: "command is required", IsError: true, ExitCode: -1}, nil
	}
	for _, re := range dangerousShellPatterns {
		if re.MatchString(command) {
			return ToolOutcome{Output: "denied by Cobble safety floor: command appears irreversibly destructive", IsError: true, ExitCode: -1, Status: "denied"}, nil
		}
	}
	timeout := b.cfg.ShellTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if in.TimeoutMS > 0 {
		requested := time.Duration(in.TimeoutMS) * time.Millisecond
		if requested > timeout {
			timeout = requested
		}
	}
	if timeout > 5*time.Minute {
		timeout = 5 * time.Minute
	}
	workdir := filepath.Join(sessionDir, "workspace")
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		return ToolOutcome{Output: "cannot create workspace: " + err.Error(), IsError: true, ExitCode: -1}, nil
	}
	actx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cpu := b.cfg.ShellCPUSec
	if cpu <= 0 {
		cpu = 60
	}
	memKB := b.cfg.ShellMemMB * 1024
	if memKB <= 0 {
		memKB = 1024 * 1024
	}
	prefix := fmt.Sprintf("ulimit -t %d 2>/dev/null; ulimit -v %d 2>/dev/null; exec bash -c \"$1\"", cpu, memKB)
	cmd := exec.CommandContext(actx, "bash", "-c", prefix, "_", command)
	cmd.Dir = workdir
	cmd.Env = b.shellEnvFor(call.SessionID, sessionDir)
	outBuf := &limitedBuffer{limit: 64 * 1024}
	errBuf := &limitedBuffer{limit: 64 * 1024}
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var timedOut bool
	cmd.Cancel = func() error {
		timedOut = true
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	cmd.WaitDelay = 3 * time.Second
	runErr := cmd.Run()
	exitCode := 0
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "exit_code: %d\n", exitCode)
	if timedOut {
		fmt.Fprintf(&sb, "timed_out: true (limit %s)\n", timeout)
	}
	if outBuf.truncated {
		sb.WriteString("stdout_truncated: true\n")
	}
	fmt.Fprintf(&sb, "stdout:\n%s\n", outBuf.String())
	if errBuf.truncated {
		sb.WriteString("stderr_truncated: true\n")
	}
	fmt.Fprintf(&sb, "stderr:\n%s\n", errBuf.String())
	out := truncateText(sb.String(), 60000)
	status := "completed"
	isError := false
	if timedOut && ctx.Err() == nil {
		status = "failed"
		isError = true
	} else if ctx.Err() != nil {
		status = "cancelled"
		isError = true
	} else if exitCode != 0 {
		// A non-zero exit is a valid observation for the model; keep the result
		// marked as an error so the UI shows a failed tool card.
		isError = true
		status = "failed"
	}
	return ToolOutcome{Output: out, IsError: isError, ExitCode: exitCode, Status: status}, nil
}

// atoiSafe is a tiny helper used by executors/tests.
func atoiSafe(v string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(v))
	return n
}
