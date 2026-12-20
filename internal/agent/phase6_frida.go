package agent

// Phase 6 Frida session unification: core-owned, governed managed Frida
// sessions behind ToolBroker (ADR-0034/0036). The legacy control-plane Frida
// handlers are reference semantics only; at runtime core needs no BFF.
//
// Every frida_* tool still enters through ToolBroker.Execute -> policy,
// approval, role authorization, ToolRun/audit/evidence, research t observation
// and session/run-end cleanup. This file only implements the device-side
// actions: server bootstrap (frida_start), managed CLI sessions
// (spawn/spawn_template/attach/session/stop) and the bounded Java smoke check.
//
// External binaries (adb, frida, frida-ps) are resolved via the injectable
// fridaRunner and executed directly (never through a shell). Tests replace the
// runner or point the COBBLE_*_BIN env overrides at fake CLI scripts; a
// missing dependency is always an explicit failure, never a fabricated success.
//
// Operator knobs (all optional): COBBLE_ADB_BIN / COBBLE_FRIDA_BIN /
// COBBLE_FRIDA_PS_BIN (explicit CLI paths), COBBLE_FRIDA_HOST +
// COBBLE_FRIDA_PORT (loopback frida-server endpoint, default 127.0.0.1:27042),
// COBBLE_FRIDA_SERVER (frida-server ELF to push when none is running yet),
// COBBLE_FRIDA_TEMPLATES_DIR (+ COBBLE_FRIDA_TEMPLATES_LOCK), and
// COBBLE_FRIDA_{READY,SMOKE,CMD}_TIMEOUT / COBBLE_FRIDA_STOP_GRACE /
// COBBLE_FRIDA_MAX_OUTPUT / COBBLE_FRIDA_TMP_DIR.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"cobble/internal/blackboard"
)

const (
	fridaServerRemotePath = "/data/local/tmp/fs19"
	fridaSmokeMarker      = "cobble.java_smoke"
	fridaDefaultHost      = "127.0.0.1"
	fridaDefaultPort      = 27042
	fridaHeartbeatScript  = "console.log('[cobble] heartbeat ready');\nsetInterval(function () {}, 1000);\n"
	fridaBuiltinSmokeJS   = "Java.perform(function () {\n  var activityThread = Java.use('android.app.ActivityThread');\n  var application = activityThread.currentApplication();\n  send({\n    type: 'cobble.java_smoke',\n    pid: Process.id,\n    arch: Process.arch,\n    package_name: application === null ? null : application.getPackageName()\n  });\n});\nsetInterval(function () {}, 1000);\n"
)

var (
	fridaTemplateIDRe = regexp.MustCompile("^[a-z][a-z0-9_]{0,63}$")
	fridaSessionIDRe  = regexp.MustCompile("^fs_[0-9a-f]{32}$")
	fridaTemplateFile = regexp.MustCompile("^[a-z0-9_]+\\.js$")
	fridaLockSHARe    = regexp.MustCompile("^[0-9a-f]{64}$")
	fridaSmokePIDRe   = regexp.MustCompile("[\"']pid[\"']\\s*:\\s*(\\d+)")
	fridaBinaryEnv    = map[string]string{"adb": "COBBLE_ADB_BIN", "frida": "COBBLE_FRIDA_BIN", "frida-ps": "COBBLE_FRIDA_PS_BIN"}
)

// fridaToolError is a governed, user-visible failure. It is formatted into a
// failed ToolOutcome (so ToolBroker still records the failed ToolRun and audit
// row) and never turned into a success result.
type fridaToolError struct {
	Code    string
	Message string
	Hint    string
}

func (e *fridaToolError) Error() string {
	if e.Hint != "" {
		return e.Message + " (" + e.Hint + ")"
	}
	return e.Message
}

func formatFridaToolError(err error) string {
	var fe *fridaToolError
	if errors.As(err, &fe) {
		msg := "frida tool failed: " + fe.Message
		if fe.Code != "" {
			msg += "\nerror_code: " + fe.Code
		}
		if fe.Hint != "" {
			msg += "\nhint: " + fe.Hint
		}
		return msg
	}
	return "frida tool failed: " + err.Error()
}

// ---- injectable process runner ----

type fridaRunRequest struct {
	Path      string
	Args      []string
	Dir       string
	Env       []string
	Timeout   time.Duration
	MaxOutput int
	StopGrace time.Duration
}

type fridaRunResult struct {
	Stdout    string
	Stderr    string
	ExitCode  int
	TimedOut  bool
	Truncated bool
}

// fridaProcess is one long-running managed Frida CLI process.
type fridaProcess interface {
	PID() int
	Running() bool
	Output() (string, bool)
	Stop() error
	WaitExit() int
}

// fridaRunner is the process boundary. Tests inject a fake runner; production
// uses execFridaRunner. LookPath is part of the boundary so fake runners can
// decide which CLIs are "installed".
type fridaRunner interface {
	LookPath(name string) (string, error)
	Run(ctx context.Context, req fridaRunRequest) fridaRunResult
	Start(req fridaRunRequest) (fridaProcess, error)
}

type execFridaRunner struct{}

func (execFridaRunner) LookPath(name string) (string, error) { return exec.LookPath(name) }

func (execFridaRunner) Run(ctx context.Context, req fridaRunRequest) fridaRunResult {
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	actx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(actx, req.Path, req.Args...)
	cmd.Dir = req.Dir
	cmd.Env = req.Env
	out := newFridaOutput(req.MaxOutput)
	cmd.Stdout = out
	cmd.Stderr = out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	cmd.WaitDelay = 2 * time.Second
	runErr := cmd.Run()
	result := fridaRunResult{}
	result.Stdout, result.Truncated = out.snapshot()
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
		} else {
			result.ExitCode = -1
		}
	}
	if errors.Is(actx.Err(), context.DeadlineExceeded) {
		result.TimedOut = true
	}
	return result
}

func (execFridaRunner) Start(req fridaRunRequest) (fridaProcess, error) {
	cmd := exec.Command(req.Path, req.Args...)
	cmd.Dir = req.Dir
	cmd.Env = req.Env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	out := newFridaOutput(req.MaxOutput)
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	grace := req.StopGrace
	if grace <= 0 {
		grace = 2 * time.Second
	}
	proc := &execFridaProcess{pid: cmd.Process.Pid, out: out, done: make(chan struct{}), grace: grace}
	go func() {
		runErr := cmd.Wait()
		code := 0
		if runErr != nil {
			var exitErr *exec.ExitError
			if errors.As(runErr, &exitErr) {
				code = exitErr.ExitCode()
			} else {
				code = -1
			}
		}
		proc.exitCode = code
		close(proc.done)
	}()
	return proc, nil
}

type execFridaProcess struct {
	pid      int
	out      *fridaOutput
	done     chan struct{}
	exitCode int
	grace    time.Duration
	stopOnce sync.Once
}

func (p *execFridaProcess) PID() int { return p.pid }

func (p *execFridaProcess) Running() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

func (p *execFridaProcess) Output() (string, bool) { return p.out.snapshot() }

func (p *execFridaProcess) WaitExit() int {
	<-p.done
	return p.exitCode
}

// Stop terminates the whole process group: SIGTERM first, then SIGKILL after
// the grace period. It also reaps the process so no zombie or descendant is
// left behind, and is safe to call more than once.
func (p *execFridaProcess) Stop() error {
	p.stopOnce.Do(func() {
		_ = syscall.Kill(-p.pid, syscall.SIGTERM)
		select {
		case <-p.done:
		case <-time.After(p.grace):
			_ = syscall.Kill(-p.pid, syscall.SIGKILL)
			<-p.done
		}
		// Clean up any descendant still in the process group.
		_ = syscall.Kill(-p.pid, syscall.SIGKILL)
	})
	return nil
}

// fridaOutput is a bounded, concurrency-safe writer shared by the process
// stdout/stderr copy goroutines.
type fridaOutput struct {
	mu        sync.Mutex
	buf       []byte
	limit     int
	truncated bool
}

func newFridaOutput(limit int) *fridaOutput {
	if limit <= 0 {
		limit = 256 * 1024
	}
	return &fridaOutput{limit: limit}
}

func (o *fridaOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.buf) < o.limit {
		remain := o.limit - len(o.buf)
		if len(p) <= remain {
			o.buf = append(o.buf, p...)
		} else {
			o.buf = append(o.buf, p[:remain]...)
			o.truncated = true
		}
	} else if len(p) > 0 {
		o.truncated = true
	}
	return len(p), nil
}

func (o *fridaOutput) snapshot() (string, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return string(append([]byte(nil), o.buf...)), o.truncated
}

// ---- locked Frida templates ----

type fridaTemplateRegistry map[string]string

func (r fridaTemplateRegistry) ids() []string {
	ids := make([]string, 0, len(r))
	for id := range r {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

type fridaTemplateLockEntry struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}

type fridaTemplateLockFile struct {
	SchemaVersion string                            `json:"schema_version"`
	Templates     map[string]fridaTemplateLockEntry `json:"templates"`
}

func fridaBuiltinTemplates() fridaTemplateRegistry {
	return fridaTemplateRegistry{
		"heartbeat":  fridaHeartbeatScript,
		"java_smoke": fridaBuiltinSmokeJS,
	}
}

func loadFridaTemplateRegistry(root, lockPath string) (fridaTemplateRegistry, error) {
	data, err := os.ReadFile(lockPath)
	if err != nil {
		return nil, &fridaToolError{Code: "frida.template_lock_invalid", Message: "Frida template lock could not be read: " + lockPath, Hint: err.Error()}
	}
	var lock fridaTemplateLockFile
	if err := json.Unmarshal(data, &lock); err != nil {
		return nil, &fridaToolError{Code: "frida.template_lock_invalid", Message: "Frida template lock is invalid JSON", Hint: err.Error()}
	}
	if lock.SchemaVersion != "1.0" {
		return nil, &fridaToolError{Code: "frida.template_lock_invalid", Message: fmt.Sprintf("Frida template lock schema_version must be 1.0 (got %q)", lock.SchemaVersion)}
	}
	if len(lock.Templates) == 0 {
		return nil, &fridaToolError{Code: "frida.template_lock_invalid", Message: "Frida template lock has no templates"}
	}
	loaded := fridaTemplateRegistry{}
	for id, entry := range lock.Templates {
		if !fridaTemplateIDRe.MatchString(id) {
			return nil, &fridaToolError{Code: "frida.template_lock_invalid", Message: fmt.Sprintf("Frida template id %q is invalid", id)}
		}
		if !fridaTemplateFile.MatchString(entry.File) {
			return nil, &fridaToolError{Code: "frida.template_lock_invalid", Message: fmt.Sprintf("Frida template file %q is invalid for %q", entry.File, id)}
		}
		if !fridaLockSHARe.MatchString(entry.SHA256) {
			return nil, &fridaToolError{Code: "frida.template_lock_invalid", Message: fmt.Sprintf("Frida template sha256 is invalid for %q", id)}
		}
		content, err := os.ReadFile(filepath.Join(root, entry.File))
		if err != nil {
			return nil, &fridaToolError{Code: "frida.template_missing", Message: fmt.Sprintf("Frida template %q could not be read from %s", id, filepath.Join(root, entry.File)), Hint: err.Error()}
		}
		if sha256HexBytes(content) != entry.SHA256 {
			return nil, &fridaToolError{Code: "frida.template_checksum_mismatch", Message: fmt.Sprintf("Frida template checksum does not match its lock file for %q", id), Hint: "restore the template or update the lock through review"}
		}
		if !utf8.Valid(content) {
			return nil, &fridaToolError{Code: "frida.template_invalid", Message: fmt.Sprintf("Frida template %q must be UTF-8", id)}
		}
		loaded[id] = string(content)
	}
	return loaded, nil
}

func (m *fridaManager) loadTemplates() (fridaTemplateRegistry, error) {
	root := strings.TrimSpace(m.templatesDir)
	if root == "" {
		root = strings.TrimSpace(os.Getenv("COBBLE_FRIDA_TEMPLATES_DIR"))
	}
	if root == "" && m.engine != nil {
		candidate := filepath.Join(m.engine.cfg.RepoRoot, "control-plane", "config", "frida-templates")
		if _, err := os.Stat(candidate + ".lock.json"); err == nil {
			root = candidate
		} else if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			root = candidate
		}
	}
	if root == "" {
		return fridaBuiltinTemplates(), nil
	}
	root = filepath.Clean(root)
	lockPath := root + ".lock.json"
	if override := strings.TrimSpace(os.Getenv("COBBLE_FRIDA_TEMPLATES_LOCK")); override != "" {
		lockPath = override
	}
	return loadFridaTemplateRegistry(root, lockPath)
}

func (m *fridaManager) loadTemplate(id string) (string, error) {
	if id == "" {
		id = "heartbeat"
	}
	if !fridaTemplateIDRe.MatchString(id) {
		return "", &fridaToolError{Code: "frida.invalid_template", Message: "invalid template_id (expected lowercase identifier)"}
	}
	reg, err := m.loadTemplates()
	if err != nil {
		return "", err
	}
	script, ok := reg[id]
	if !ok {
		return "", &fridaToolError{
			Code:    "frida.template_unknown",
			Message: fmt.Sprintf("Frida template %q is not in the allowlist", id),
			Hint:    "available templates: " + strings.Join(reg.ids(), ", "),
		}
	}
	return script, nil
}

// ---- manager ----

type fridaManager struct {
	engine *Engine
	runner fridaRunner
	now    func() time.Time
	sleep  func(time.Duration)

	tmpDir       string
	host         string
	port         int
	readyTimeout time.Duration
	smokeTimeout time.Duration
	cmdTimeout   time.Duration
	stopGrace    time.Duration
	pollInterval time.Duration
	maxOutput    int
	binPaths     map[string]string
	templatesDir string

	mu       sync.Mutex
	sessions map[string]*fridaSession
	stopped  map[string]fridaSessionSnapshot
	starting map[string]string
}

type fridaSession struct {
	id             string
	agentSessionID string
	mode           string
	templateID     string
	packageName    string
	serial         string
	targetPID      int
	process        fridaProcess
	processPID     int
	startedAt      time.Time
	logPath        string
}

type fridaSessionSnapshot struct {
	SessionID       string
	AgentSessionID  string
	Mode            string
	TemplateID      string
	PackageName     string
	Serial          string
	TargetPID       int
	ProcessPID      int
	Status          string
	ExitCode        int
	Reused          bool
	StartedAt       string
	StoppedAt       string
	Output          string
	OutputTruncated bool
	Log             string
	LogTruncated    bool
}

func (s fridaSessionSnapshot) render() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "summary: Frida %s session %s is %s for %s\n", s.Mode, s.SessionID, s.Status, s.PackageName)
	fmt.Fprintf(&sb, "session_id: %s\n", s.SessionID)
	fmt.Fprintf(&sb, "mode: %s\n", s.Mode)
	fmt.Fprintf(&sb, "template_id: %s\n", s.TemplateID)
	fmt.Fprintf(&sb, "package_name: %s\n", s.PackageName)
	fmt.Fprintf(&sb, "serial: %s\n", s.Serial)
	if s.TargetPID > 0 {
		fmt.Fprintf(&sb, "target_pid: %d\n", s.TargetPID)
	}
	fmt.Fprintf(&sb, "process_pid: %d\n", s.ProcessPID)
	fmt.Fprintf(&sb, "status: %s\n", s.Status)
	fmt.Fprintf(&sb, "reused: %v\n", s.Reused)
	fmt.Fprintf(&sb, "started_at: %s\n", s.StartedAt)
	if s.StoppedAt != "" {
		fmt.Fprintf(&sb, "stopped_at: %s\n", s.StoppedAt)
	}
	if s.Status == "stopped" || s.Status == "exited" || s.Status == "failed" {
		fmt.Fprintf(&sb, "exit_code: %d\n", s.ExitCode)
	}
	fmt.Fprintf(&sb, "output_truncated: %v\n", s.OutputTruncated)
	fmt.Fprintf(&sb, "log_truncated: %v\n", s.LogTruncated)
	fmt.Fprintf(&sb, "output:\n%s\n", s.Output)
	if s.Log != "" {
		fmt.Fprintf(&sb, "log:\n%s\n", s.Log)
	}
	return sb.String()
}

func newFridaSessionID() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		binary.LittleEndian.PutUint64(buf[:8], uint64(time.Now().UnixNano()))
	}
	return "fs_" + hex.EncodeToString(buf[:])
}

func newFridaManager(e *Engine) *fridaManager {
	tmpDir := ""
	if e != nil && e.cfg.SessionsDir != "" {
		dataDir := filepath.Dir(strings.TrimSuffix(e.cfg.SessionsDir, string(os.PathSeparator)))
		if dataDir != "" && dataDir != "." {
			tmpDir = filepath.Join(dataDir, "frida")
		}
	}
	if tmpDir == "" || tmpDir == "." {
		tmpDir = filepath.Join("var", "data", "frida")
	}
	if v := strings.TrimSpace(os.Getenv("COBBLE_FRIDA_TMP_DIR")); v != "" {
		tmpDir = v
	}
	host := strings.TrimSpace(os.Getenv("COBBLE_FRIDA_HOST"))
	if host == "" {
		host = fridaDefaultHost
	}
	port := fridaDefaultPort
	for _, key := range []string{"COBBLE_FRIDA_PORT", "COBBLE_DEVICE_FRIDA_SERVER_PORT"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 65535 {
				port = n
				break
			}
		}
	}
	m := &fridaManager{
		engine:       e,
		runner:       execFridaRunner{},
		now:          time.Now,
		sleep:        time.Sleep,
		tmpDir:       tmpDir,
		host:         host,
		port:         port,
		readyTimeout: envDuration("COBBLE_FRIDA_READY_TIMEOUT", 500*time.Millisecond),
		smokeTimeout: envDuration("COBBLE_FRIDA_SMOKE_TIMEOUT", 20*time.Second),
		cmdTimeout:   envDuration("COBBLE_FRIDA_CMD_TIMEOUT", 15*time.Second),
		stopGrace:    envDuration("COBBLE_FRIDA_STOP_GRACE", 2*time.Second),
		pollInterval: 25 * time.Millisecond,
		maxOutput:    256 * 1024,
		binPaths:     map[string]string{},
		templatesDir: strings.TrimSpace(os.Getenv("COBBLE_FRIDA_TEMPLATES_DIR")),
		sessions:     map[string]*fridaSession{},
		stopped:      map[string]fridaSessionSnapshot{},
		starting:     map[string]string{},
	}
	if v := strings.TrimSpace(os.Getenv("COBBLE_FRIDA_MAX_OUTPUT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1024 && n <= 4<<20 {
			m.maxOutput = n
		}
	}
	return m
}

func (m *fridaManager) hostSpec() string {
	host := m.host
	if host == "" {
		host = fridaDefaultHost
	}
	return net.JoinHostPort(host, strconv.Itoa(m.port))
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return info.Mode()&0o111 != 0
}

// findBinary resolves one CLI path: explicit manager override, then COBBLE_*_BIN
// env override, then PATH via the injectable runner.
func (m *fridaManager) findBinary(name string) (string, error) {
	if p := strings.TrimSpace(m.binPaths[name]); p != "" {
		if isExecutableFile(p) {
			return p, nil
		}
		return "", &fridaToolError{Code: "frida.dependency_invalid", Message: fmt.Sprintf("%s binary override is missing or not executable: %s", name, p)}
	}
	if key := fridaBinaryEnv[name]; key != "" {
		if p := strings.TrimSpace(os.Getenv(key)); p != "" {
			if isExecutableFile(p) {
				return p, nil
			}
			return "", &fridaToolError{Code: "frida.dependency_invalid", Message: fmt.Sprintf("%s binary from %s is missing or not executable: %s", name, key, p)}
		}
	}
	return m.runner.LookPath(name)
}

type fridaBins struct {
	adb     string
	frida   string
	fridaPS string
}

func (m *fridaManager) requireFridaDependencies() (fridaBins, error) {
	bins := fridaBins{}
	var problems []string
	bind := func(name string, hint string) string {
		path, err := m.findBinary(name)
		if err == nil {
			return path
		}
		var fe *fridaToolError
		if errors.As(err, &fe) {
			problems = append(problems, fe.Message)
		} else {
			problems = append(problems, hint)
		}
		return ""
	}
	bins.adb = bind("adb", "device unavailable: adb not found in PATH (install Android platform-tools)")
	bins.frida = bind("frida", "frida unavailable: frida not found in PATH (install frida-tools)")
	bins.fridaPS = bind("frida-ps", "frida unavailable: frida-ps not found in PATH (install frida-tools)")
	if len(problems) > 0 {
		return bins, &fridaToolError{Code: "device.dependency_missing", Message: "dependency missing: " + strings.Join(problems, "; ")}
	}
	return bins, nil
}

func (m *fridaManager) commandEnvDir(b *ToolBroker, call ToolCall) (string, []string) {
	if b != nil && call.SessionID != "" {
		sessionDir := b.sessionDir(call.SessionID)
		workspace := filepath.Join(sessionDir, "workspace")
		_ = os.MkdirAll(workspace, 0o755)
		return workspace, b.shellEnvFor(call.SessionID, sessionDir)
	}
	_ = os.MkdirAll(m.tmpDir, 0o755)
	return m.tmpDir, os.Environ()
}

func (m *fridaManager) runCLI(ctx context.Context, b *ToolBroker, call ToolCall, path string, args []string, timeout time.Duration) fridaRunResult {
	if timeout <= 0 {
		timeout = m.cmdTimeout
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	dir, env := m.commandEnvDir(b, call)
	return m.runner.Run(ctx, fridaRunRequest{Path: path, Args: args, Dir: dir, Env: env, Timeout: timeout, MaxOutput: m.maxOutput})
}

func joinFridaRunOutput(res fridaRunResult) string {
	switch {
	case res.Stdout != "" && res.Stderr != "":
		return res.Stdout + "\n" + res.Stderr
	case res.Stdout != "":
		return res.Stdout
	default:
		return res.Stderr
	}
}

func (m *fridaManager) runCommand(ctx context.Context, b *ToolBroker, call ToolCall, path string, args []string, timeout time.Duration, what, code string) (fridaRunResult, string, error) {
	if timeout <= 0 {
		timeout = m.cmdTimeout
	}
	res := m.runCLI(ctx, b, call, path, args, timeout)
	combined := strings.TrimSpace(joinFridaRunOutput(res))
	if res.TimedOut {
		return res, combined, &fridaToolError{Code: code + "_timeout", Message: fmt.Sprintf("%s timed out after %s", what, timeout), Hint: truncateText(combined, 500)}
	}
	if res.ExitCode != 0 {
		return res, combined, &fridaToolError{Code: code, Message: fmt.Sprintf("%s failed (exit %d)", what, res.ExitCode), Hint: truncateText(combined, 500)}
	}
	return res, combined, nil
}

type adbDevice struct {
	serial string
	state  string
}

func parseAdbDevices(output string) []adbDevice {
	var devices []adbDevice
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of devices") || strings.HasPrefix(line, "*") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		devices = append(devices, adbDevice{serial: fields[0], state: fields[1]})
	}
	return devices
}

func (m *fridaManager) resolveSerial(ctx context.Context, b *ToolBroker, call ToolCall, bins fridaBins, requested string) (string, error) {
	res, _, err := m.runCommand(ctx, b, call, bins.adb, []string{"devices", "-l"}, m.cmdTimeout, "adb devices -l", "device.adb_devices_failed")
	if err != nil {
		return "", err
	}
	devices := parseAdbDevices(res.Stdout)
	if requested != "" {
		for _, d := range devices {
			if d.serial != requested {
				continue
			}
			if d.state != "device" {
				return "", &fridaToolError{Code: "device.not_ready", Message: fmt.Sprintf("the requested ADB device %s is not ready (state %s)", requested, d.state)}
			}
			return requested, nil
		}
		return "", &fridaToolError{Code: "device.not_connected", Message: fmt.Sprintf("the requested ADB device %s is not connected", requested)}
	}
	var connected []adbDevice
	for _, d := range devices {
		if d.state == "device" {
			connected = append(connected, d)
		}
	}
	if len(connected) == 1 {
		return connected[0].serial, nil
	}
	if len(connected) == 0 {
		if len(devices) > 0 {
			return "", &fridaToolError{Code: "device.not_ready", Message: "no ADB device is ready", Hint: "connected devices: " + strings.Join(deviceSerials(devices), ", ")}
		}
		return "", &fridaToolError{Code: "device.not_connected", Message: "no ADB device is connected", Hint: "start the emulator/device and verify adb devices"}
	}
	return "", &fridaToolError{Code: "device.serial_required", Message: "more than one ADB device is connected; pass serial", Hint: "available: " + strings.Join(deviceSerials(connected), ", ")}
}

func deviceSerials(devices []adbDevice) []string {
	out := make([]string, 0, len(devices))
	for _, d := range devices {
		out = append(out, d.serial+"("+d.state+")")
	}
	return out
}

func (m *fridaManager) packageInstalled(ctx context.Context, b *ToolBroker, call ToolCall, bins fridaBins, serial, packageName string) (bool, error) {
	res, _, err := m.runCommand(ctx, b, call, bins.adb, []string{"-s", serial, "shell", "pm", "list", "packages", packageName}, m.cmdTimeout, "adb package query", "device.adb_package_query_failed")
	if err != nil {
		return false, err
	}
	expected := "package:" + packageName
	for _, line := range strings.Split(res.Stdout, "\n") {
		if strings.TrimSpace(line) == expected {
			return true, nil
		}
	}
	return false, nil
}

func (m *fridaManager) fridaVersion(ctx context.Context, b *ToolBroker, call ToolCall, bins fridaBins) (string, error) {
	res, _, err := m.runCommand(ctx, b, call, bins.frida, []string{"--version"}, m.cmdTimeout, "frida --version", "device.frida_unavailable")
	if err != nil {
		return "", err
	}
	version := ""
	if lines := strings.Split(strings.TrimSpace(res.Stdout), "\n"); len(lines) > 0 {
		version = strings.TrimSpace(lines[0])
	}
	if version == "" {
		return "", &fridaToolError{Code: "device.frida_unavailable", Message: "frida --version returned no version"}
	}
	if want := strings.TrimSpace(os.Getenv("COBBLE_FRIDA_EXPECTED_VERSION")); want != "" && version != want {
		return "", &fridaToolError{Code: "device.frida_version_mismatch", Message: fmt.Sprintf("Frida CLI version %s does not match the expected version %s", version, want)}
	}
	return version, nil
}

type fridaApplication struct {
	PID        int
	Name       string
	Identifier string
}

func (m *fridaManager) listApplications(ctx context.Context, b *ToolBroker, call ToolCall, bins fridaBins) ([]fridaApplication, error) {
	args := []string{"-H", m.hostSpec(), "-a", "-j", "-e"}
	res := m.runCLI(ctx, b, call, bins.fridaPS, args, m.cmdTimeout)
	if res.TimedOut {
		return nil, &fridaToolError{Code: "device.frida_ps_timeout", Message: "Frida application enumeration timed out"}
	}
	if res.ExitCode != 0 {
		return nil, &fridaToolError{
			Code:    "device.frida_server_unavailable",
			Message: "Frida server is not reachable at " + m.hostSpec(),
			Hint:    "run frida_start before opening a session; " + truncateText(strings.TrimSpace(joinFridaRunOutput(res)), 300),
		}
	}
	raw := strings.TrimSpace(res.Stdout)
	if idx := strings.IndexByte(raw, '['); idx > 0 {
		raw = raw[idx:]
	}
	if end := strings.LastIndexByte(raw, ']'); end >= 0 && end+1 < len(raw) {
		raw = raw[:end+1]
	}
	var items []struct {
		PID        int    `json:"pid"`
		Name       string `json:"name"`
		Identifier string `json:"identifier"`
	}
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, &fridaToolError{Code: "device.frida_ps_invalid", Message: "frida-ps returned invalid JSON", Hint: truncateText(raw, 200)}
	}
	apps := make([]fridaApplication, 0, len(items))
	for _, it := range items {
		apps = append(apps, fridaApplication{PID: it.PID, Name: it.Name, Identifier: it.Identifier})
	}
	return apps, nil
}

func (m *fridaManager) probeFridaServer(ctx context.Context, b *ToolBroker, call ToolCall, bins fridaBins) error {
	args := []string{"-H", m.hostSpec(), "-a", "-j", "-e"}
	res := m.runCLI(ctx, b, call, bins.fridaPS, args, m.cmdTimeout)
	if res.TimedOut {
		return &fridaToolError{Code: "device.frida_server_unreachable", Message: "Frida server readiness probe timed out at " + m.hostSpec()}
	}
	if res.ExitCode != 0 {
		return &fridaToolError{
			Code:    "device.frida_server_unreachable",
			Message: "Frida server is not reachable at " + m.hostSpec(),
			Hint:    truncateText(strings.TrimSpace(joinFridaRunOutput(res)), 300),
		}
	}
	return nil
}

// ---- template / output helpers ----

func boundFridaText(s string, limit int) (string, bool) {
	if limit <= 0 || len(s) <= limit {
		return s, false
	}
	return truncateText(s, limit), true
}

func readBoundedTail(path string, limit int) (string, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", false, err
	}
	if limit <= 0 {
		limit = 64 * 1024
	}
	if info.Size() <= int64(limit) {
		data, err := io.ReadAll(f)
		return string(data), false, err
	}
	if _, err := f.Seek(info.Size()-int64(limit), io.SeekStart); err != nil {
		return "", false, err
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)))
	return string(data), true, err
}

func (m *fridaManager) processOutput(s *fridaSession) (string, bool) {
	raw, truncated := s.process.Output()
	text, over := boundFridaText(RedactResearchText(raw), m.maxOutput)
	return text, truncated || over
}

func (m *fridaManager) logOutput(s *fridaSession) (string, bool) {
	if s.logPath == "" {
		return "", false
	}
	raw, truncated, err := readBoundedTail(s.logPath, m.maxOutput)
	if err != nil {
		return "", false
	}
	text, over := boundFridaText(RedactResearchText(raw), m.maxOutput)
	return text, truncated || over
}

func (m *fridaManager) sessionOutputText(s *fridaSession) string {
	out, _ := m.processOutput(s)
	logText, _ := m.logOutput(s)
	if len(logText) > len(out) {
		return logText
	}
	return out
}

func (m *fridaManager) buildSnapshot(s *fridaSession, status string, exitCode int, reused bool) fridaSessionSnapshot {
	out, outTruncated := m.processOutput(s)
	logText, logTruncated := m.logOutput(s)
	snap := fridaSessionSnapshot{
		SessionID: s.id, AgentSessionID: s.agentSessionID, Mode: s.mode, TemplateID: s.templateID,
		PackageName: s.packageName, Serial: s.serial, TargetPID: s.targetPID, ProcessPID: s.processPID,
		Status: status, ExitCode: exitCode, Reused: reused,
		StartedAt: s.startedAt.UTC().Format(time.RFC3339),
		Output:    out, OutputTruncated: outTruncated, Log: logText, LogTruncated: logTruncated,
	}
	if status == "stopped" || status == "exited" || status == "failed" {
		snap.StoppedAt = m.now().UTC().Format(time.RFC3339)
	}
	return snap
}

func (m *fridaManager) removeSessionLog(logPath string) {
	if logPath != "" {
		_ = os.Remove(logPath)
	}
}

func (m *fridaManager) trimStoppedLocked() {
	const maxStopped = 64
	if len(m.stopped) <= maxStopped {
		return
	}
	type entry struct {
		id        string
		stoppedAt string
	}
	entries := make([]entry, 0, len(m.stopped))
	for id, snap := range m.stopped {
		entries = append(entries, entry{id: id, stoppedAt: snap.StoppedAt})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].stoppedAt < entries[j].stoppedAt })
	for i := 0; i < len(entries)-maxStopped; i++ {
		delete(m.stopped, entries[i].id)
	}
}

// reapLocked moves exited live sessions into the stopped snapshot map. Caller
// must hold m.mu.
func (m *fridaManager) reapLocked() {
	for id, s := range m.sessions {
		if s.process.Running() {
			continue
		}
		delete(m.sessions, id)
		_ = s.process.Stop()
		code := s.process.WaitExit()
		snap := m.buildSnapshot(s, "exited", code, false)
		m.removeSessionLog(s.logPath)
		m.stopped[id] = snap
	}
	m.trimStoppedLocked()
}

func (m *fridaManager) readSession(agentSessionID, sessionID string) (fridaSessionSnapshot, error) {
	if err := validateFridaSessionID(sessionID); err != nil {
		return fridaSessionSnapshot{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reapLocked()
	if snap, ok := m.stopped[sessionID]; ok {
		if snap.AgentSessionID != agentSessionID {
			return fridaSessionSnapshot{}, fridaSessionNotFound(sessionID)
		}
		return snap, nil
	}
	s := m.sessions[sessionID]
	if s == nil || s.agentSessionID != agentSessionID {
		return fridaSessionSnapshot{}, fridaSessionNotFound(sessionID)
	}
	return m.buildSnapshot(s, "running", 0, false), nil
}

func (m *fridaManager) stopSession(agentSessionID, sessionID string) (fridaSessionSnapshot, error) {
	return m.stopSessionInternal(agentSessionID, sessionID)
}

// stopSessionInternal stops one managed session and kills its process group.
// When owner is non-empty the session must belong to that agent session.
func (m *fridaManager) stopSessionInternal(owner, sessionID string) (fridaSessionSnapshot, error) {
	if err := validateFridaSessionID(sessionID); err != nil {
		return fridaSessionSnapshot{}, err
	}
	m.mu.Lock()
	m.reapLocked()
	if snap, ok := m.stopped[sessionID]; ok {
		if owner != "" && snap.AgentSessionID != owner {
			m.mu.Unlock()
			return fridaSessionSnapshot{}, fridaSessionNotFound(sessionID)
		}
		m.mu.Unlock()
		return snap, nil
	}
	s := m.sessions[sessionID]
	if s == nil || (owner != "" && s.agentSessionID != owner) {
		m.mu.Unlock()
		return fridaSessionSnapshot{}, fridaSessionNotFound(sessionID)
	}
	delete(m.sessions, sessionID)
	// Hold the serial reservation until the process group is fully stopped so
	// a concurrent start cannot overlap two Frida processes on one device.
	m.starting[s.serial] = sessionID
	m.mu.Unlock()

	stopErr := s.process.Stop()
	code := s.process.WaitExit()
	snap := m.buildSnapshot(s, "stopped", code, false)
	m.removeSessionLog(s.logPath)

	m.mu.Lock()
	m.stopped[sessionID] = snap
	if m.starting[s.serial] == sessionID {
		delete(m.starting, s.serial)
	}
	m.trimStoppedLocked()
	m.mu.Unlock()
	if stopErr != nil {
		return snap, &fridaToolError{Code: "frida.stop_failed", Message: "failed to stop Frida session: " + stopErr.Error()}
	}
	return snap, nil
}

func (m *fridaManager) closeSession(agentSessionID string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	var ids []string
	for id, s := range m.sessions {
		if s.agentSessionID == agentSessionID {
			ids = append(ids, id)
		}
	}
	m.mu.Unlock()
	for _, id := range ids {
		_, _ = m.stopSessionInternal(agentSessionID, id)
	}
}

func (m *fridaManager) closeAll() {
	if m == nil {
		return
	}
	m.mu.Lock()
	ids := make([]string, 0, len(m.sessions))
	for id := range m.sessions {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		_, _ = m.stopSessionInternal("", id)
	}
}

func fridaSessionNotFound(sessionID string) error {
	return &fridaToolError{Code: "device.frida_session_not_found", Message: fmt.Sprintf("Frida session %s was not found in this agent session", sessionID)}
}

// ---- input validation ----

func decodeFridaInput(raw json.RawMessage, dst any) error {
	if len(raw) == 0 || string(raw) == "null" {
		raw = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return &fridaToolError{Code: "frida.invalid_input", Message: "invalid input: " + err.Error()}
	}
	return nil
}

func validateFridaPackage(name string) error {
	if strings.TrimSpace(name) == "" {
		return &fridaToolError{Code: "frida.invalid_input", Message: "package_name is required"}
	}
	if !packageNameRe.MatchString(name) {
		return &fridaToolError{Code: "frida.invalid_input", Message: "invalid package_name (expected reverse-DNS Android package name)"}
	}
	return nil
}

func validateFridaSerial(serial string) error {
	if serial != "" && !deviceSerialRe.MatchString(serial) {
		return &fridaToolError{Code: "frida.invalid_input", Message: "invalid serial (expected 1-128 chars of [A-Za-z0-9._:-])"}
	}
	return nil
}

func validateFridaSessionID(id string) error {
	if !fridaSessionIDRe.MatchString(id) {
		return &fridaToolError{Code: "frida.invalid_input", Message: "invalid session_id (expected fs_<32 lowercase hex>)"}
	}
	return nil
}

// ---- frida_start ----

func parseFridaServerProcess(output string) (user, pid, name string, found bool) {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 3 {
			continue
		}
		candidate := fields[len(fields)-1]
		if candidate == "fs19" || strings.HasPrefix(candidate, "frida-server") {
			return fields[0], fields[len(fields)-2], candidate, true
		}
	}
	return "", "", "", false
}

func fridaDeviceArchitecture(abi string) (string, error) {
	switch strings.TrimSpace(abi) {
	case "x86_64":
		return "x86_64", nil
	case "x86":
		return "x86", nil
	case "arm64-v8a":
		return "AArch64", nil
	case "armeabi-v7a":
		return "ARM", nil
	default:
		return "", &fridaToolError{Code: "device.abi_unsupported", Message: "connected device ABI is not supported: " + abi}
	}
}

func fridaServerBinaryInfo(path string) (arch, digest string, err error) {
	info, statErr := os.Stat(path)
	if statErr != nil || info.IsDir() {
		return "", "", &fridaToolError{Code: "device.frida_server_missing", Message: "Frida Android server file is missing: " + path}
	}
	f, openErr := os.Open(path)
	if openErr != nil {
		return "", "", &fridaToolError{Code: "device.frida_server_unreadable", Message: "Frida Android server could not be read: " + path}
	}
	defer f.Close()
	header := make([]byte, 20)
	if _, readErr := io.ReadFull(f, header); readErr != nil || !bytes.Equal(header[:4], []byte{0x7f, 'E', 'L', 'F'}) {
		return "", "", &fridaToolError{Code: "device.frida_server_invalid", Message: "Frida Android server is not an ELF file: " + path}
	}
	machine := binary.LittleEndian.Uint16(header[18:20])
	switch machine {
	case 3:
		arch = "x86"
	case 40:
		arch = "ARM"
	case 62:
		arch = "x86_64"
	case 183:
		arch = "AArch64"
	default:
		arch = "unknown"
	}
	if _, seekErr := f.Seek(0, io.SeekStart); seekErr != nil {
		return "", "", &fridaToolError{Code: "device.frida_server_unreadable", Message: "Frida Android server could not be read: " + path}
	}
	h := sha256.New()
	if _, copyErr := io.Copy(h, f); copyErr != nil {
		return "", "", &fridaToolError{Code: "device.frida_server_unreadable", Message: "Frida Android server could not be read: " + path}
	}
	return arch, hex.EncodeToString(h.Sum(nil)), nil
}

func (m *fridaManager) resolveFridaServerBinary() (string, error) {
	for _, key := range []string{"COBBLE_FRIDA_SERVER", "COBBLE_FRIDA_SERVER_BIN"} {
		if p := strings.TrimSpace(os.Getenv(key)); p != "" {
			return p, nil
		}
	}
	return "", &fridaToolError{
		Code:    "device.frida_server_not_configured",
		Message: "frida-server is not running on the device and no local frida-server binary is configured",
		Hint:    "set COBBLE_FRIDA_SERVER to a compatible frida-server ELF, or start frida-server on the device and retry",
	}
}

func (m *fridaManager) handleStart(ctx context.Context, b *ToolBroker, call ToolCall) (ToolOutcome, error) {
	var in struct {
		PackageName string `json:"package_name"`
		Serial      string `json:"serial"`
		Spawn       bool   `json:"spawn"`
	}
	if err := decodeFridaInput(call.Input, &in); err != nil {
		return ToolOutcome{}, err
	}
	if err := validateFridaPackage(in.PackageName); err != nil {
		return ToolOutcome{}, err
	}
	if err := validateFridaSerial(in.Serial); err != nil {
		return ToolOutcome{}, err
	}
	if in.Spawn {
		return ToolOutcome{}, &fridaToolError{
			Code:    "device.frida_spawn_not_supported",
			Message: "frida_start does not start a persistent spawn session",
			Hint:    "start the Frida server with frida_start and then use frida_spawn for a managed spawn session",
		}
	}
	bins, err := m.requireFridaDependencies()
	if err != nil {
		return ToolOutcome{}, err
	}
	serial, err := m.resolveSerial(ctx, b, call, bins, in.Serial)
	if err != nil {
		return ToolOutcome{}, err
	}
	installed, err := m.packageInstalled(ctx, b, call, bins, serial, in.PackageName)
	if err != nil {
		return ToolOutcome{}, err
	}
	if !installed {
		return ToolOutcome{}, &fridaToolError{Code: "device.package_not_installed", Message: fmt.Sprintf("the requested package is not installed on %s: %s", serial, in.PackageName)}
	}
	version, err := m.fridaVersion(ctx, b, call, bins)
	if err != nil {
		return ToolOutcome{}, err
	}

	var commandLog strings.Builder
	psRes := m.runCLI(ctx, b, call, bins.adb, []string{"-s", serial, "shell", "ps", "-A", "-o", "USER,PID,NAME"}, m.cmdTimeout)
	if psRes.TimedOut {
		return ToolOutcome{}, &fridaToolError{Code: "device.process_timeout", Message: "adb ps timed out"}
	}
	user, pid, _, existing := "", "", "", false
	if psRes.ExitCode == 0 {
		user, pid, _, existing = parseFridaServerProcess(psRes.Stdout)
	}

	port := m.port
	forwardArgs := []string{"-s", serial, "forward", fmt.Sprintf("tcp:%d", port), fmt.Sprintf("tcp:%d", port)}
	alreadyRunning := false
	var serverSHA string
	if existing && strings.EqualFold(user, "root") {
		alreadyRunning = true
		_, fout, err := m.runCommand(ctx, b, call, bins.adb, forwardArgs, m.cmdTimeout, "adb forward", "device.frida_forward_failed")
		if err != nil {
			return ToolOutcome{}, err
		}
		fmt.Fprintf(&commandLog, "forward: %s\n", fout)
	} else {
		if existing {
			_, kout, err := m.runCommand(ctx, b, call, bins.adb, []string{"-s", serial, "shell", "kill", pid}, m.cmdTimeout, "adb kill stale frida-server", "device.frida_stop_failed")
			if err != nil {
				return ToolOutcome{}, err
			}
			fmt.Fprintf(&commandLog, "kill_stale: %s\n", kout)
		}
		serverPath, err := m.resolveFridaServerBinary()
		if err != nil {
			return ToolOutcome{}, err
		}
		abiRes, _, err := m.runCommand(ctx, b, call, bins.adb, []string{"-s", serial, "shell", "getprop", "ro.product.cpu.abi"}, m.cmdTimeout, "adb getprop ro.product.cpu.abi", "device.adb_getprop_failed")
		if err != nil {
			return ToolOutcome{}, err
		}
		deviceABI := strings.TrimSpace(abiRes.Stdout)
		deviceArch, err := fridaDeviceArchitecture(deviceABI)
		if err != nil {
			return ToolOutcome{}, err
		}
		serverArch, sha, err := fridaServerBinaryInfo(serverPath)
		if err != nil {
			return ToolOutcome{}, err
		}
		if !strings.EqualFold(deviceArch, serverArch) {
			return ToolOutcome{}, &fridaToolError{Code: "device.frida_arch_mismatch", Message: fmt.Sprintf("Frida server architecture %s does not match the connected device ABI %s", serverArch, deviceABI), Hint: "use a frida-server build matching the device"}
		}
		serverSHA = sha
		_, pushOut, err := m.runCommand(ctx, b, call, bins.adb, []string{"-s", serial, "push", serverPath, fridaServerRemotePath}, m.cmdTimeout, "adb push frida-server", "device.frida_push_failed")
		if err != nil {
			return ToolOutcome{}, err
		}
		fmt.Fprintf(&commandLog, "push: %s\n", pushOut)
		_, chmodOut, err := m.runCommand(ctx, b, call, bins.adb, []string{"-s", serial, "shell", "chmod", "755", fridaServerRemotePath}, m.cmdTimeout, "adb chmod frida-server", "device.frida_chmod_failed")
		if err != nil {
			return ToolOutcome{}, err
		}
		fmt.Fprintf(&commandLog, "chmod: %s\n", chmodOut)
		_, forwardOut, err := m.runCommand(ctx, b, call, bins.adb, forwardArgs, m.cmdTimeout, "adb forward", "device.frida_forward_failed")
		if err != nil {
			return ToolOutcome{}, err
		}
		fmt.Fprintf(&commandLog, "forward: %s\n", forwardOut)
		launchCommand := fmt.Sprintf("su -c 'nohup %s -l 127.0.0.1:%d >/dev/null 2>&1 &'", fridaServerRemotePath, port)
		_, launchOut, err := m.runCommand(ctx, b, call, bins.adb, []string{"-s", serial, "shell", launchCommand}, m.cmdTimeout, "adb launch frida-server", "device.frida_launch_failed")
		if err != nil {
			return ToolOutcome{}, err
		}
		fmt.Fprintf(&commandLog, "launch: %s\n", launchOut)

		started := false
		for attempt := 0; attempt < 6; attempt++ {
			check := m.runCLI(ctx, b, call, bins.adb, []string{"-s", serial, "shell", "ps", "-A", "-o", "USER,PID,NAME"}, m.cmdTimeout)
			if check.TimedOut {
				return ToolOutcome{}, &fridaToolError{Code: "device.process_timeout", Message: "adb ps timed out while waiting for frida-server"}
			}
			if check.ExitCode == 0 {
				if u, _, _, ok := parseFridaServerProcess(check.Stdout); ok && strings.EqualFold(u, "root") {
					started = true
					break
				}
			}
			if attempt < 5 {
				m.sleep(150 * time.Millisecond)
			}
		}
		if !started {
			return ToolOutcome{}, &fridaToolError{
				Code:    "device.frida_start_failed",
				Message: "Frida server did not remain running as root on " + serial,
				Hint:    truncateText(strings.TrimSpace(commandLog.String()), 500),
			}
		}
	}

	if err := m.probeFridaServer(ctx, b, call, bins); err != nil {
		return ToolOutcome{}, err
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "summary: Frida server %s is running on %s:%d\n", version, serial, port)
	fmt.Fprintf(&sb, "serial: %s\n", serial)
	fmt.Fprintf(&sb, "package_name: %s\n", in.PackageName)
	fmt.Fprintf(&sb, "frida_version: %s\n", version)
	fmt.Fprintf(&sb, "forward_port: %d\n", port)
	fmt.Fprintf(&sb, "server_running: true\n")
	fmt.Fprintf(&sb, "already_running: %v\n", alreadyRunning)
	fmt.Fprintf(&sb, "frida_server_sha256: %s\n", serverSHA)
	if commandLog.Len() > 0 {
		fmt.Fprintf(&sb, "command_output:\n%s\n", truncateText(RedactResearchText(strings.TrimSpace(commandLog.String())), 4000))
	}
	return ToolOutcome{Output: sb.String(), Status: "completed"}, nil
}

// ---- managed sessions ----

func fridaSessionArgs(mode, packageName string, targetPID int, host, logPath, script string) []string {
	args := []string{"-H", host}
	if mode == "attach" {
		args = append(args, "-p", strconv.Itoa(targetPID))
	} else {
		args = append(args, "-f", packageName, "--kill-on-exit")
	}
	args = append(args, "-o", logPath, "-e", script, "--exit-on-error", "--no-auto-reload")
	return args
}

func (m *fridaManager) startManagedSession(ctx context.Context, b *ToolBroker, call ToolCall, mode, packageName, serial, templateID, script string) (fridaSessionSnapshot, error) {
	bins, err := m.requireFridaDependencies()
	if err != nil {
		return fridaSessionSnapshot{}, err
	}
	resolvedSerial, err := m.resolveSerial(ctx, b, call, bins, serial)
	if err != nil {
		return fridaSessionSnapshot{}, err
	}
	sessionID := newFridaSessionID()

	m.mu.Lock()
	m.reapLocked()
	for _, existing := range m.sessions {
		if existing.agentSessionID == call.SessionID && existing.serial == resolvedSerial && existing.packageName == packageName &&
			existing.mode == mode && existing.templateID == templateID && existing.process.Running() {
			snap := m.buildSnapshot(existing, "running", 0, true)
			m.mu.Unlock()
			return snap, nil
		}
	}
	if _, busy := m.starting[resolvedSerial]; busy {
		m.mu.Unlock()
		return fridaSessionSnapshot{}, &fridaToolError{Code: "device.frida_session_conflict", Message: "Frida session conflict: another Frida session is already starting on this device (" + resolvedSerial + ")"}
	}
	for _, existing := range m.sessions {
		if existing.serial == resolvedSerial {
			m.mu.Unlock()
			return fridaSessionSnapshot{}, &fridaToolError{Code: "device.frida_session_conflict", Message: "Frida session conflict: another Frida session already owns this device (" + resolvedSerial + ")"}
		}
	}
	m.starting[resolvedSerial] = sessionID
	m.mu.Unlock()

	releaseReservation := func() {
		m.mu.Lock()
		if m.starting[resolvedSerial] == sessionID {
			delete(m.starting, resolvedSerial)
		}
		m.mu.Unlock()
	}

	apps, err := m.listApplications(ctx, b, call, bins)
	if err != nil {
		releaseReservation()
		return fridaSessionSnapshot{}, err
	}
	knownPIDs := map[int]bool{}
	targetPID := 0
	for _, app := range apps {
		if app.Identifier != packageName {
			continue
		}
		knownPIDs[app.PID] = true
		if targetPID == 0 {
			targetPID = app.PID
		}
	}
	if mode == "attach" && targetPID == 0 {
		releaseReservation()
		return fridaSessionSnapshot{}, &fridaToolError{Code: "device.package_not_running", Message: "the requested package is not running: " + packageName}
	}

	sessionDir := b.sessionDir(call.SessionID)
	workspace := filepath.Join(sessionDir, "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		releaseReservation()
		return fridaSessionSnapshot{}, &fridaToolError{Code: "frida.session_start_failed", Message: "cannot create session workspace: " + err.Error()}
	}
	logDir := filepath.Join(m.tmpDir, "frida-sessions")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		releaseReservation()
		return fridaSessionSnapshot{}, &fridaToolError{Code: "frida.session_start_failed", Message: "cannot create Frida session log directory: " + err.Error()}
	}
	logPath := filepath.Join(logDir, sessionID+".log")
	args := fridaSessionArgs(mode, packageName, targetPID, m.hostSpec(), logPath, script)
	proc, err := m.runner.Start(fridaRunRequest{
		Path: bins.frida, Args: args, Dir: workspace, Env: b.shellEnvFor(call.SessionID, sessionDir),
		MaxOutput: m.maxOutput, StopGrace: m.stopGrace,
	})
	if err != nil {
		releaseReservation()
		m.removeSessionLog(logPath)
		return fridaSessionSnapshot{}, &fridaToolError{Code: "frida.session_start_failed", Message: "cannot start Frida CLI session: " + err.Error()}
	}
	session := &fridaSession{
		id: sessionID, agentSessionID: call.SessionID, mode: mode, templateID: templateID,
		packageName: packageName, serial: resolvedSerial, targetPID: targetPID,
		process: proc, processPID: proc.PID(), startedAt: m.now(), logPath: logPath,
	}

	abortStart := func() error {
		_ = proc.Stop()
		code := proc.WaitExit()
		out := m.sessionOutputText(session)
		m.removeSessionLog(logPath)
		releaseReservation()
		return &fridaToolError{
			Code:    "frida.session_exited",
			Message: fmt.Sprintf("Frida %s session exited before becoming ready (exit %d)", mode, code),
			Hint:    truncateText(strings.TrimSpace(out), 500),
		}
	}

	if !proc.Running() {
		return fridaSessionSnapshot{}, abortStart()
	}
	deadline := time.Now().Add(m.readyTimeout)
	for m.readyTimeout > 0 && time.Now().Before(deadline) {
		if !proc.Running() {
			return fridaSessionSnapshot{}, abortStart()
		}
		if ctx.Err() != nil {
			_ = proc.Stop()
			proc.WaitExit()
			m.removeSessionLog(logPath)
			releaseReservation()
			return fridaSessionSnapshot{}, ctx.Err()
		}
		m.sleep(m.pollInterval)
	}
	if !proc.Running() {
		return fridaSessionSnapshot{}, abortStart()
	}

	if mode == "spawn" {
		if after, listErr := m.listApplications(ctx, b, call, bins); listErr == nil {
			newPIDs := map[int]bool{}
			for _, app := range after {
				if app.Identifier == packageName && !knownPIDs[app.PID] {
					newPIDs[app.PID] = true
				}
			}
			if len(newPIDs) == 1 {
				for pid := range newPIDs {
					session.targetPID = pid
				}
			}
		}
	}

	m.mu.Lock()
	if m.starting[resolvedSerial] == sessionID {
		delete(m.starting, resolvedSerial)
	}
	m.sessions[sessionID] = session
	snap := m.buildSnapshot(session, "running", 0, false)
	m.mu.Unlock()
	return snap, nil
}

func (m *fridaManager) handleSessionStart(ctx context.Context, b *ToolBroker, call ToolCall) (ToolOutcome, error) {
	switch call.ToolName {
	case "frida_spawn", "frida_attach":
		var in struct {
			PackageName string `json:"package_name"`
			Serial      string `json:"serial"`
		}
		if err := decodeFridaInput(call.Input, &in); err != nil {
			return ToolOutcome{}, err
		}
		if err := validateFridaPackage(in.PackageName); err != nil {
			return ToolOutcome{}, err
		}
		if err := validateFridaSerial(in.Serial); err != nil {
			return ToolOutcome{}, err
		}
		mode := "spawn"
		if call.ToolName == "frida_attach" {
			mode = "attach"
		}
		script, err := m.loadTemplate("heartbeat")
		if err != nil {
			return ToolOutcome{}, err
		}
		snap, err := m.startManagedSession(ctx, b, call, mode, in.PackageName, in.Serial, "heartbeat", script)
		if err != nil {
			return ToolOutcome{}, err
		}
		return ToolOutcome{Output: snap.render(), Status: "completed"}, nil

	case "frida_spawn_template":
		var in struct {
			PackageName string `json:"package_name"`
			Serial      string `json:"serial"`
			TemplateID  string `json:"template_id"`
		}
		if err := decodeFridaInput(call.Input, &in); err != nil {
			return ToolOutcome{}, err
		}
		if err := validateFridaPackage(in.PackageName); err != nil {
			return ToolOutcome{}, err
		}
		if err := validateFridaSerial(in.Serial); err != nil {
			return ToolOutcome{}, err
		}
		templateID := strings.TrimSpace(in.TemplateID)
		if templateID == "" {
			templateID = "heartbeat"
		}
		script, err := m.loadTemplate(templateID)
		if err != nil {
			return ToolOutcome{}, err
		}
		snap, err := m.startManagedSession(ctx, b, call, "spawn", in.PackageName, in.Serial, templateID, script)
		if err != nil {
			return ToolOutcome{}, err
		}
		return ToolOutcome{Output: snap.render(), Status: "completed"}, nil
	}
	return ToolOutcome{}, &fridaToolError{Code: "frida.unknown_action", Message: "unknown frida session action: " + call.ToolName}
}

func (m *fridaManager) handleSessionRead(call ToolCall) (ToolOutcome, error) {
	var in struct {
		SessionID string `json:"session_id"`
	}
	if err := decodeFridaInput(call.Input, &in); err != nil {
		return ToolOutcome{}, err
	}
	snap, err := m.readSession(call.SessionID, in.SessionID)
	if err != nil {
		return ToolOutcome{}, err
	}
	return ToolOutcome{Output: snap.render(), Status: "completed"}, nil
}

func (m *fridaManager) handleStop(call ToolCall) (ToolOutcome, error) {
	var in struct {
		SessionID string `json:"session_id"`
	}
	if err := decodeFridaInput(call.Input, &in); err != nil {
		return ToolOutcome{}, err
	}
	snap, err := m.stopSession(call.SessionID, in.SessionID)
	if err != nil {
		return ToolOutcome{}, err
	}
	return ToolOutcome{Output: snap.render(), Status: "completed"}, nil
}

// ---- java smoke ----

func fridaParseSmokePID(output string) int {
	m := fridaSmokePIDRe.FindStringSubmatch(output)
	if len(m) < 2 {
		return 0
	}
	pid, err := strconv.Atoi(m[1])
	if err != nil || pid <= 0 {
		return 0
	}
	return pid
}

func (m *fridaManager) handleJavaSmoke(ctx context.Context, b *ToolBroker, call ToolCall) (ToolOutcome, error) {
	var in struct {
		PackageName string `json:"package_name"`
		Serial      string `json:"serial"`
		Mode        string `json:"mode"`
	}
	if err := decodeFridaInput(call.Input, &in); err != nil {
		return ToolOutcome{}, err
	}
	if err := validateFridaPackage(in.PackageName); err != nil {
		return ToolOutcome{}, err
	}
	if err := validateFridaSerial(in.Serial); err != nil {
		return ToolOutcome{}, err
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = "attach"
	}
	if mode != "attach" && mode != "spawn" {
		return ToolOutcome{}, &fridaToolError{Code: "frida.invalid_input", Message: "invalid mode (expected attach or spawn)"}
	}
	script, err := m.loadTemplate("java_smoke")
	if err != nil {
		return ToolOutcome{}, err
	}
	bins, err := m.requireFridaDependencies()
	if err != nil {
		return ToolOutcome{}, err
	}
	serial, err := m.resolveSerial(ctx, b, call, bins, in.Serial)
	if err != nil {
		return ToolOutcome{}, err
	}
	installed, err := m.packageInstalled(ctx, b, call, bins, serial, in.PackageName)
	if err != nil {
		return ToolOutcome{}, err
	}
	if !installed {
		return ToolOutcome{}, &fridaToolError{Code: "device.package_not_installed", Message: fmt.Sprintf("the requested package is not installed on %s: %s", serial, in.PackageName)}
	}
	targetPID := 0
	if mode == "attach" {
		apps, err := m.listApplications(ctx, b, call, bins)
		if err != nil {
			return ToolOutcome{}, err
		}
		for _, app := range apps {
			if app.Identifier == in.PackageName {
				targetPID = app.PID
				break
			}
		}
		if targetPID == 0 {
			return ToolOutcome{}, &fridaToolError{Code: "device.package_not_running", Message: "the requested package is not running: " + in.PackageName}
		}
	}

	secs := m.smokeTimeout.Seconds()
	if secs < 0.1 {
		secs = 0.1
	}
	args := []string{"-H", m.hostSpec(), "-q", "-t", strconv.FormatFloat(secs, 'f', 1, 64)}
	if mode == "attach" {
		args = append(args, "-p", strconv.Itoa(targetPID))
	} else {
		args = append(args, "-f", in.PackageName, "--kill-on-exit")
	}
	args = append(args, "-e", script, "--exit-on-error", "--no-auto-reload")

	dir, env := m.commandEnvDir(b, call)
	res := m.runner.Run(ctx, fridaRunRequest{Path: bins.frida, Args: args, Dir: dir, Env: env, Timeout: m.smokeTimeout, MaxOutput: m.maxOutput})
	rawOutput := joinFridaRunOutput(res)
	if res.TimedOut {
		return ToolOutcome{}, &fridaToolError{Code: "device.frida_smoke_timeout", Message: "Frida Java smoke timed out", Hint: truncateText(strings.TrimSpace(rawOutput), 500)}
	}
	if res.ExitCode != 0 {
		return ToolOutcome{}, &fridaToolError{Code: "device.frida_smoke_failed", Message: "Frida Java smoke process failed", Hint: truncateText(strings.TrimSpace(rawOutput), 500)}
	}
	if !strings.Contains(rawOutput, fridaSmokeMarker) {
		return ToolOutcome{}, &fridaToolError{Code: "device.frida_smoke_failed", Message: "Frida Java smoke did not report its expected marker", Hint: truncateText(strings.TrimSpace(rawOutput), 500)}
	}
	parsedPID := fridaParseSmokePID(rawOutput)
	if mode == "attach" {
		// Attach keeps the pid resolved from the live application list, matching
		// the legacy handler; the smoke-reported pid is only a fallback.
		if targetPID == 0 && parsedPID > 0 {
			targetPID = parsedPID
		}
	} else {
		targetPID = parsedPID
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "summary: Java smoke passed for %s\n", in.PackageName)
	fmt.Fprintf(&sb, "mode: %s\n", mode)
	fmt.Fprintf(&sb, "package_name: %s\n", in.PackageName)
	fmt.Fprintf(&sb, "serial: %s\n", serial)
	if targetPID > 0 {
		fmt.Fprintf(&sb, "target_pid: %d\n", targetPID)
	}
	fmt.Fprintf(&sb, "smoke_marker: %s\n", fridaSmokeMarker)
	fmt.Fprintf(&sb, "output_truncated: %v\n", res.Truncated)
	fmt.Fprintf(&sb, "output:\n%s\n", truncateText(RedactResearchText(rawOutput), m.maxOutput))
	return ToolOutcome{Output: sb.String(), Status: "completed"}, nil
}

// ---- ToolBroker entry point ----

func (b *ToolBroker) executeFridaTool(ctx context.Context, call ToolCall, _ blackboard.AgentToolRun) (ToolOutcome, error) {
	if b.engine == nil || b.engine.eco == nil || b.engine.eco.frida == nil {
		return ToolOutcome{Output: "frida session manager is not configured", IsError: true, ExitCode: -1, Status: "failed"}, nil
	}
	out, err := b.engine.eco.frida.execute(ctx, b, call)
	if err != nil {
		return ToolOutcome{Output: formatFridaToolError(err), IsError: true, ExitCode: -1, Status: "failed"}, nil
	}
	if out.Status == "" {
		out.Status = "completed"
	}
	return out, nil
}

func (m *fridaManager) execute(ctx context.Context, b *ToolBroker, call ToolCall) (ToolOutcome, error) {
	switch call.ToolName {
	case "frida_start":
		return m.handleStart(ctx, b, call)
	case "frida_spawn", "frida_attach", "frida_spawn_template":
		return m.handleSessionStart(ctx, b, call)
	case "frida_session":
		return m.handleSessionRead(call)
	case "frida_stop":
		return m.handleStop(call)
	case "frida_java_smoke":
		return m.handleJavaSmoke(ctx, b, call)
	}
	return ToolOutcome{}, &fridaToolError{Code: "frida.unknown_action", Message: "unknown frida action: " + call.ToolName}
}
