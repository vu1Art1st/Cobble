package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"cobble/internal/blackboard"
)

// ---- deterministic Frida test doubles ----

type toolExecResult struct {
	out ToolOutcome
	err error
}

type fakeFridaRunner struct {
	mu        sync.Mutex
	lookPaths map[string]string
	runFn     func(req fridaRunRequest) fridaRunResult
	startFn   func(req fridaRunRequest) (fridaProcess, error)
	runReqs   []fridaRunRequest
	startReqs []fridaRunRequest
}

func newFakeFridaRunner() *fakeFridaRunner {
	return &fakeFridaRunner{lookPaths: map[string]string{
		"adb": "/fake/bin/adb", "frida": "/fake/bin/frida", "frida-ps": "/fake/bin/frida-ps",
	}}
}

func (f *fakeFridaRunner) LookPath(name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.lookPaths[name]; ok && p != "" {
		return p, nil
	}
	return "", exec.ErrNotFound
}

func (f *fakeFridaRunner) Run(_ context.Context, req fridaRunRequest) fridaRunResult {
	f.mu.Lock()
	f.runReqs = append(f.runReqs, req)
	fn := f.runFn
	f.mu.Unlock()
	if fn == nil {
		return defaultFridaRun(req)
	}
	return fn(req)
}

func (f *fakeFridaRunner) Start(req fridaRunRequest) (fridaProcess, error) {
	f.mu.Lock()
	f.startReqs = append(f.startReqs, req)
	fn := f.startFn
	f.mu.Unlock()
	if fn == nil {
		return newFakeFridaProcess(9000), nil
	}
	return fn(req)
}

func (f *fakeFridaRunner) setRunFn(fn func(req fridaRunRequest) fridaRunResult) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runFn = fn
}

func (f *fakeFridaRunner) setStartFn(fn func(req fridaRunRequest) (fridaProcess, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startFn = fn
}

func (f *fakeFridaRunner) runRequests() []fridaRunRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fridaRunRequest(nil), f.runReqs...)
}

func (f *fakeFridaRunner) startRequests() []fridaRunRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fridaRunRequest(nil), f.startReqs...)
}

func (f *fakeFridaRunner) runCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.runReqs)
}

func (f *fakeFridaRunner) startCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.startReqs)
}

type fakeFridaProcess struct {
	mu         sync.Mutex
	pid        int
	running    bool
	output     string
	truncated  bool
	exitCode   int
	stopCalls  int
	stopErr    error
	done       chan struct{}
	finishOnce sync.Once
}

func newFakeFridaProcess(pid int) *fakeFridaProcess {
	return &fakeFridaProcess{pid: pid, running: true, done: make(chan struct{})}
}

func (p *fakeFridaProcess) PID() int { return p.pid }

func (p *fakeFridaProcess) Running() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

func (p *fakeFridaProcess) Output() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.output, p.truncated
}

func (p *fakeFridaProcess) Stop() error {
	p.mu.Lock()
	p.stopCalls++
	err := p.stopErr
	p.mu.Unlock()
	p.finish(0)
	return err
}

func (p *fakeFridaProcess) WaitExit() int {
	<-p.done
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.exitCode
}

func (p *fakeFridaProcess) finish(code int) {
	p.finishOnce.Do(func() {
		p.mu.Lock()
		p.running = false
		p.exitCode = code
		p.mu.Unlock()
		close(p.done)
	})
}

func (p *fakeFridaProcess) exit(code int) { p.finish(code) }

func (p *fakeFridaProcess) setOutput(out string, truncated bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.output = out
	p.truncated = truncated
}

func (p *fakeFridaProcess) stopCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stopCalls
}

func fridaArgPresent(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

func fridaArgValue(args []string, flag string) (string, bool) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1], true
		}
	}
	return "", false
}

func fridaAdjacent(args []string, first, second string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == first && args[i+1] == second {
			return true
		}
	}
	return false
}

// defaultFridaRun simulates a healthy adb/frida-ps/frida toolchain.
func defaultFridaRun(req fridaRunRequest) fridaRunResult {
	switch filepath.Base(req.Path) {
	case "frida-ps":
		return fridaRunResult{Stdout: "[{\"pid\":3612,\"name\":\"Target\",\"identifier\":\"com.example.target\"}]"}
	case "frida":
		if fridaArgPresent(req.Args, "--version") {
			return fridaRunResult{Stdout: "16.7.19\n"}
		}
		return fridaRunResult{Stdout: "[fake-frida] ok\n"}
	case "adb":
		switch {
		case fridaArgPresent(req.Args, "devices"):
			return fridaRunResult{Stdout: "List of devices attached\nemulator-5554\tdevice\n"}
		case fridaArgPresent(req.Args, "pm"):
			pkg := "com.example.target"
			if len(req.Args) > 0 {
				pkg = req.Args[len(req.Args)-1]
			}
			return fridaRunResult{Stdout: "package:" + pkg + "\n"}
		case fridaArgPresent(req.Args, "ps"):
			return fridaRunResult{Stdout: "USER PID NAME\nroot 4242 fs19\n"}
		case fridaArgPresent(req.Args, "getprop"):
			return fridaRunResult{Stdout: "x86_64\n"}
		default:
			return fridaRunResult{Stdout: "ok\n"}
		}
	}
	return fridaRunResult{Stdout: "ok\n"}
}

// installFakeFrida swaps the engine's Frida manager for a fast, deterministic
// fake-runner manager. It clears binary/template env overrides so host tooling
// cannot influence the test.
func installFakeFrida(t *testing.T, e *Engine, runner *fakeFridaRunner) *fridaManager {
	t.Helper()
	for _, key := range []string{
		"COBBLE_ADB_BIN", "COBBLE_FRIDA_BIN", "COBBLE_FRIDA_PS_BIN", "COBBLE_FRIDA_SERVER",
		"COBBLE_FRIDA_SERVER_BIN", "COBBLE_FRIDA_EXPECTED_VERSION", "COBBLE_FRIDA_TEMPLATES_DIR",
		"COBBLE_FRIDA_TEMPLATES_LOCK",
	} {
		t.Setenv(key, "")
	}
	m := newFridaManager(e)
	m.runner = runner
	m.tmpDir = t.TempDir()
	m.readyTimeout = 3 * time.Millisecond
	m.pollInterval = time.Millisecond
	m.cmdTimeout = 150 * time.Millisecond
	m.smokeTimeout = 2 * time.Second
	m.stopGrace = 100 * time.Millisecond
	m.maxOutput = 64 * 1024
	m.now = func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC) }
	e.eco.frida = m
	return m
}

func newFridaTest(t *testing.T, runner *fakeFridaRunner) (*Engine, *fridaManager, blackboard.AgentSession) {
	t.Helper()
	e := phase3Engine(t, nil)
	m := installFakeFrida(t, e, runner)
	solver, err := e.CreateSessionWithRole("frida test", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	return e, m, solver
}

func allowFridaTools(t *testing.T, e *Engine) {
	t.Helper()
	addAllowRule(t, e, "allow-frida", "frida_*", "", 100)
}

var fridaSessionIDExtractRe = regexp.MustCompile("session_id: (fs_[0-9a-f]{32})")

func fridaSessionIDFromOutput(t *testing.T, output string) string {
	t.Helper()
	m := fridaSessionIDExtractRe.FindStringSubmatch(output)
	if len(m) != 2 {
		t.Fatalf("no valid session_id in output:\n%s", output)
	}
	return m[1]
}

func fridaJSONSessionID(id string) string {
	return fmt.Sprintf("{\"session_id\":%q}", id)
}

func newFridaSolver(t *testing.T, e *Engine, name string) blackboard.AgentSession {
	t.Helper()
	sess, err := e.CreateSessionWithRole(name, "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

// ---- session lifecycle ----

func TestFridaSessionSpawnAttachTemplateAndStopLifecycle(t *testing.T) {
	runner := newFakeFridaRunner()
	var mu sync.Mutex
	nextPID := 9000
	var procs []*fakeFridaProcess
	liveSpawn := false
	runner.runFn = func(req fridaRunRequest) fridaRunResult {
		if filepath.Base(req.Path) == "frida-ps" {
			if _, ok := fridaArgValue(req.Args, "-H"); !ok {
				return fridaRunResult{ExitCode: 1, Stderr: "missing -H"}
			}
			mu.Lock()
			spawned := liveSpawn
			mu.Unlock()
			if spawned {
				return fridaRunResult{Stdout: "[{\"pid\":3612,\"name\":\"Target\",\"identifier\":\"com.example.target\"},{\"pid\":3886,\"name\":\"Target\",\"identifier\":\"com.example.target\"}]"}
			}
			return fridaRunResult{Stdout: "[{\"pid\":3612,\"name\":\"Target\",\"identifier\":\"com.example.target\"}]"}
		}
		return defaultFridaRun(req)
	}
	runner.setStartFn(func(req fridaRunRequest) (fridaProcess, error) {
		mu.Lock()
		defer mu.Unlock()
		proc := newFakeFridaProcess(nextPID)
		nextPID++
		procs = append(procs, proc)
		liveSpawn = fridaArgPresent(req.Args, "-f")
		return proc, nil
	})
	e, _, solver := newFridaTest(t, runner)
	allowFridaTools(t, e)

	out := p3Execute(t, e, solver.ID, "frida_spawn", "{\"package_name\":\"com.example.target\"}")
	if out.IsError {
		t.Fatalf("frida_spawn failed: %+v", out)
	}
	if strings.Contains(out.Output, "not available in the phase-3 core adapter") {
		t.Fatalf("frida_spawn still reports the old unavailable adapter: %s", out.Output)
	}
	id := fridaSessionIDFromOutput(t, out.Output)
	for _, want := range []string{
		"summary: Frida spawn session " + id + " is running for com.example.target",
		"session_id: " + id,
		"mode: spawn",
		"template_id: heartbeat",
		"package_name: com.example.target",
		"serial: emulator-5554",
		"target_pid: 3886",
		"process_pid: 9000",
		"status: running",
		"reused: false",
		"started_at: 2026-12-20T12:00:00Z",
		"output_truncated: false",
		"output:",
	} {
		if !strings.Contains(out.Output, want) {
			t.Fatalf("spawn output missing %q:\n%s", want, out.Output)
		}
	}
	if extractEvidenceID(out.Output) == "" {
		t.Fatalf("successful frida_spawn must create a t observation:\n%s", out.Output)
	}

	starts := runner.startRequests()
	if len(starts) != 1 {
		t.Fatalf("expected 1 managed process start, got %d", len(starts))
	}
	args := starts[0].Args
	if v, ok := fridaArgValue(args, "-H"); !ok || v != "127.0.0.1:27042" {
		t.Fatalf("spawn missing -H host: %v", args)
	}
	if v, ok := fridaArgValue(args, "-f"); !ok || v != "com.example.target" {
		t.Fatalf("spawn missing -f package: %v", args)
	}
	if !fridaArgPresent(args, "--kill-on-exit") {
		t.Fatalf("spawn must pass --kill-on-exit: %v", args)
	}
	if script, ok := fridaArgValue(args, "-e"); !ok || !strings.Contains(script, "[cobble] heartbeat ready") {
		t.Fatalf("spawn must pass the locked heartbeat script: %v", args)
	}
	if logPath, ok := fridaArgValue(args, "-o"); !ok || filepath.Base(logPath) != id+".log" {
		t.Fatalf("spawn must pass the session log path: %v", args)
	}
	if !fridaArgPresent(args, "--exit-on-error") || !fridaArgPresent(args, "--no-auto-reload") {
		t.Fatalf("spawn missing exit-on-error/no-auto-reload: %v", args)
	}

	// session query returns live status and output.
	query := p3Execute(t, e, solver.ID, "frida_session", fridaJSONSessionID(id))
	if query.IsError || !strings.Contains(query.Output, "session_id: "+id) || !strings.Contains(query.Output, "status: running") || !strings.Contains(query.Output, "process_pid: 9000") {
		t.Fatalf("frida_session live query: %+v", query)
	}
	if extractEvidenceID(query.Output) == "" {
		t.Fatalf("frida_session should create a t observation:\n%s", query.Output)
	}

	// identical call reuses the live session.
	reuse := p3Execute(t, e, solver.ID, "frida_spawn", "{\"package_name\":\"com.example.target\"}")
	if reuse.IsError || !strings.Contains(reuse.Output, "reused: true") || fridaSessionIDFromOutput(t, reuse.Output) != id {
		t.Fatalf("spawn reuse mismatch: %+v", reuse)
	}
	if runner.startCount() != 1 {
		t.Fatalf("reused spawn must not start another process, starts=%d", runner.startCount())
	}

	// another agent session cannot read, stop or reuse the device.
	other := newFridaSolver(t, e, "frida other")
	conflict := p3Execute(t, e, other.ID, "frida_spawn", "{\"package_name\":\"com.example.target\"}")
	if !conflict.IsError || !strings.Contains(conflict.Output, "conflict") || !strings.Contains(conflict.Output, "already owns") {
		t.Fatalf("same-device conflict must be explicit: %+v", conflict)
	}
	if runner.startCount() != 1 {
		t.Fatalf("conflicting spawn must not start a process")
	}
	readOther := p3Execute(t, e, other.ID, "frida_session", fridaJSONSessionID(id))
	if !readOther.IsError || !strings.Contains(readOther.Output, "not found") {
		t.Fatalf("cross-session read must be refused: %+v", readOther)
	}
	stopOther := p3Execute(t, e, other.ID, "frida_stop", fridaJSONSessionID(id))
	if !stopOther.IsError || !strings.Contains(stopOther.Output, "not found") {
		t.Fatalf("cross-session stop must be refused: %+v", stopOther)
	}
	if !procs[0].Running() {
		t.Fatalf("cross-session stop must not kill the owner process")
	}

	// owner stop kills the process and is idempotent.
	stop := p3Execute(t, e, solver.ID, "frida_stop", fridaJSONSessionID(id))
	if stop.IsError || !strings.Contains(stop.Output, "status: stopped") || !strings.Contains(stop.Output, "exit_code: 0") || !strings.Contains(stop.Output, "stopped_at: 2026-12-20T12:00:00Z") {
		t.Fatalf("frida_stop: %+v", stop)
	}
	if procs[0].Running() || procs[0].stopCount() == 0 {
		t.Fatalf("frida_stop must stop the managed process (running=%v stopCalls=%d)", procs[0].Running(), procs[0].stopCount())
	}
	stopAgain := p3Execute(t, e, solver.ID, "frida_stop", fridaJSONSessionID(id))
	if stopAgain.IsError || !strings.Contains(stopAgain.Output, "status: stopped") {
		t.Fatalf("frida_stop must be idempotent: %+v", stopAgain)
	}
	afterStop := p3Execute(t, e, solver.ID, "frida_session", fridaJSONSessionID(id))
	if afterStop.IsError || !strings.Contains(afterStop.Output, "status: stopped") {
		t.Fatalf("session query after stop: %+v", afterStop)
	}

	// attach resolves the running package pid and passes -p (never -f).
	attach := p3Execute(t, e, solver.ID, "frida_attach", "{\"package_name\":\"com.example.target\"}")
	if attach.IsError || !strings.Contains(attach.Output, "mode: attach") || !strings.Contains(attach.Output, "target_pid: 3612") {
		t.Fatalf("frida_attach: %+v", attach)
	}
	attachID := fridaSessionIDFromOutput(t, attach.Output)
	attachArgs := runner.startRequests()[1].Args
	if v, ok := fridaArgValue(attachArgs, "-p"); !ok || v != "3612" {
		t.Fatalf("attach must pass -p <pid>: %v", attachArgs)
	}
	if fridaArgPresent(attachArgs, "-f") || fridaArgPresent(attachArgs, "--kill-on-exit") {
		t.Fatalf("attach must not pass spawn flags: %v", attachArgs)
	}
	if res := p3Execute(t, e, solver.ID, "frida_stop", fridaJSONSessionID(attachID)); res.IsError {
		t.Fatalf("stop attach session: %+v", res)
	}

	// spawn_template uses the named locked template.
	tmpl := p3Execute(t, e, solver.ID, "frida_spawn_template", "{\"package_name\":\"com.example.target\",\"template_id\":\"java_smoke\"}")
	if tmpl.IsError || !strings.Contains(tmpl.Output, "template_id: java_smoke") {
		t.Fatalf("frida_spawn_template: %+v", tmpl)
	}
	tmplID := fridaSessionIDFromOutput(t, tmpl.Output)
	tmplArgs := runner.startRequests()[2].Args
	if script, ok := fridaArgValue(tmplArgs, "-e"); !ok || !strings.Contains(script, "cobble.java_smoke") || !strings.Contains(script, "ActivityThread") {
		t.Fatalf("spawn_template must pass the java_smoke template: %v", tmplArgs)
	}
	if res := p3Execute(t, e, solver.ID, "frida_stop", fridaJSONSessionID(tmplID)); res.IsError {
		t.Fatalf("stop template session: %+v", res)
	}

	// omitted template_id defaults to heartbeat.
	def := p3Execute(t, e, solver.ID, "frida_spawn_template", "{\"package_name\":\"com.example.target\"}")
	if def.IsError || !strings.Contains(def.Output, "template_id: heartbeat") {
		t.Fatalf("default template spawn: %+v", def)
	}
	if res := p3Execute(t, e, solver.ID, "frida_stop", fridaJSONSessionID(fridaSessionIDFromOutput(t, def.Output))); res.IsError {
		t.Fatalf("stop default template session: %+v", res)
	}

	// unknown template is rejected before any process starts.
	before := runner.startCount()
	unknown := p3Execute(t, e, solver.ID, "frida_spawn_template", "{\"package_name\":\"com.example.target\",\"template_id\":\"arbitrary\"}")
	if !unknown.IsError || !strings.Contains(unknown.Output, "not in the allowlist") || !strings.Contains(unknown.Output, "frida.template_unknown") {
		t.Fatalf("unknown template: %+v", unknown)
	}
	if runner.startCount() != before {
		t.Fatalf("unknown template must not start a process")
	}
}

// ---- frida_start ----

func writeFakeELF(t *testing.T, path string, machine uint16) {
	t.Helper()
	header := make([]byte, 64)
	copy(header[:4], []byte{0x7f, 'E', 'L', 'F'})
	header[18] = byte(machine)
	header[19] = byte(machine >> 8)
	if err := os.WriteFile(path, header, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestFridaStartServerBootstrapAndDependencies(t *testing.T) {
	t.Run("missing dependencies fail explicitly", func(t *testing.T) {
		runner := newFakeFridaRunner()
		runner.lookPaths = map[string]string{}
		e, _, solver := newFridaTest(t, runner)
		allowFridaTools(t, e)
		out := p3Execute(t, e, solver.ID, "frida_start", "{\"package_name\":\"com.example.target\"}")
		if !out.IsError || !strings.Contains(out.Output, "dependency missing") {
			t.Fatalf("missing deps must fail explicitly: %+v", out)
		}
		for _, want := range []string{"adb not found in PATH", "frida not found in PATH", "frida-ps not found in PATH"} {
			if !strings.Contains(out.Output, want) {
				t.Fatalf("missing dependency message %q not in:\n%s", want, out.Output)
			}
		}
		if runner.runCount() != 0 || runner.startCount() != 0 {
			t.Fatalf("no command may run when dependencies are missing")
		}
	})

	t.Run("spawn flag is rejected", func(t *testing.T) {
		runner := newFakeFridaRunner()
		e, _, solver := newFridaTest(t, runner)
		allowFridaTools(t, e)
		out := p3Execute(t, e, solver.ID, "frida_start", "{\"package_name\":\"com.example.target\",\"spawn\":true}")
		if !out.IsError || !strings.Contains(out.Output, "persistent spawn") || !strings.Contains(out.Output, "frida_spawn") {
			t.Fatalf("spawn=true must be rejected: %+v", out)
		}
		if runner.runCount() != 0 {
			t.Fatalf("frida_start must not execute anything for spawn=true")
		}
	})

	t.Run("input validation", func(t *testing.T) {
		runner := newFakeFridaRunner()
		e, _, solver := newFridaTest(t, runner)
		allowFridaTools(t, e)
		cases := []struct {
			input string
			want  string
		}{
			{"{}", "package_name is required"},
			{"{\"package_name\":\"Not A Package\"}", "invalid package_name"},
			{"{\"package_name\":\"com.example.target\",\"serial\":\"../bad\"}", "invalid serial"},
			{"{\"package_name\":\"com.example.target\",\"bogus\":1}", "invalid input"},
		}
		for _, tc := range cases {
			out := p3Execute(t, e, solver.ID, "frida_start", tc.input)
			if !out.IsError || !strings.Contains(out.Output, tc.want) {
				t.Fatalf("input %s: want %q in %+v", tc.input, tc.want, out)
			}
		}
		if runner.runCount() != 0 {
			t.Fatalf("invalid inputs must not invoke external commands")
		}
	})

	t.Run("device resolution errors", func(t *testing.T) {
		runner := newFakeFridaRunner()
		e, _, solver := newFridaTest(t, runner)
		allowFridaTools(t, e)
		runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
			if fridaArgPresent(req.Args, "devices") {
				return fridaRunResult{Stdout: "List of devices attached\n"}
			}
			return defaultFridaRun(req)
		})
		out := p3Execute(t, e, solver.ID, "frida_start", "{\"package_name\":\"com.example.target\"}")
		if !out.IsError || !strings.Contains(out.Output, "no ADB device is connected") {
			t.Fatalf("no device: %+v", out)
		}

		runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
			if fridaArgPresent(req.Args, "devices") {
				return fridaRunResult{Stdout: "List of devices attached\nemulator-5554\tdevice\nemulator-5556\tdevice\n"}
			}
			return defaultFridaRun(req)
		})
		out = p3Execute(t, e, solver.ID, "frida_start", "{\"package_name\":\"com.example.target\"}")
		if !out.IsError || !strings.Contains(out.Output, "more than one ADB device is connected") {
			t.Fatalf("multiple devices: %+v", out)
		}

		runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
			if fridaArgPresent(req.Args, "devices") {
				return fridaRunResult{Stdout: "List of devices attached\nemulator-5554\tdevice\n"}
			}
			return defaultFridaRun(req)
		})
		out = p3Execute(t, e, solver.ID, "frida_start", "{\"package_name\":\"com.example.target\",\"serial\":\"emulator-9999\"}")
		if !out.IsError || !strings.Contains(out.Output, "not connected") {
			t.Fatalf("missing serial: %+v", out)
		}

		runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
			if fridaArgPresent(req.Args, "devices") {
				return fridaRunResult{Stdout: "List of devices attached\nemulator-5554\tunauthorized\n"}
			}
			return defaultFridaRun(req)
		})
		out = p3Execute(t, e, solver.ID, "frida_start", "{\"package_name\":\"com.example.target\",\"serial\":\"emulator-5554\"}")
		if !out.IsError || !strings.Contains(out.Output, "not ready") {
			t.Fatalf("device not ready: %+v", out)
		}
	})

	t.Run("package must be installed", func(t *testing.T) {
		runner := newFakeFridaRunner()
		e, _, solver := newFridaTest(t, runner)
		allowFridaTools(t, e)
		runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
			if fridaArgPresent(req.Args, "pm") {
				return fridaRunResult{Stdout: "package:com.other.app\n"}
			}
			return defaultFridaRun(req)
		})
		out := p3Execute(t, e, solver.ID, "frida_start", "{\"package_name\":\"com.example.target\"}")
		if !out.IsError || !strings.Contains(out.Output, "not installed") {
			t.Fatalf("package not installed: %+v", out)
		}
	})

	t.Run("already running root server is forwarded and probed", func(t *testing.T) {
		runner := newFakeFridaRunner()
		e, _, solver := newFridaTest(t, runner)
		allowFridaTools(t, e)
		out := p3Execute(t, e, solver.ID, "frida_start", "{\"package_name\":\"com.example.target\"}")
		if out.IsError {
			t.Fatalf("frida_start already-running: %+v", out)
		}
		for _, want := range []string{
			"serial: emulator-5554", "frida_version: 16.7.19", "forward_port: 27042",
			"server_running: true", "already_running: true",
		} {
			if !strings.Contains(out.Output, want) {
				t.Fatalf("start output missing %q:\n%s", want, out.Output)
			}
		}
		if extractEvidenceID(out.Output) == "" {
			t.Fatalf("frida_start success must create t evidence:\n%s", out.Output)
		}
		sawForward, sawProbe := false, false
		for _, req := range runner.runRequests() {
			base := filepath.Base(req.Path)
			if base == "adb" && fridaArgPresent(req.Args, "forward") {
				sawForward = true
				if !fridaAdjacent(req.Args, "tcp:27042", "tcp:27042") {
					t.Fatalf("forward args: %v", req.Args)
				}
			}
			if base == "frida-ps" {
				sawProbe = true
				if v, ok := fridaArgValue(req.Args, "-H"); !ok || v != "127.0.0.1:27042" {
					t.Fatalf("probe args: %v", req.Args)
				}
			}
			if base == "adb" && (fridaArgPresent(req.Args, "push") || fridaArgPresent(req.Args, "chmod")) {
				t.Fatalf("already-running server must not be pushed/chmodded: %v", req.Args)
			}
		}
		if !sawForward || !sawProbe {
			t.Fatalf("expected forward (%v) and frida-ps probe (%v)", sawForward, sawProbe)
		}
	})

	t.Run("unreachable server fails readiness probe", func(t *testing.T) {
		runner := newFakeFridaRunner()
		e, _, solver := newFridaTest(t, runner)
		allowFridaTools(t, e)
		runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
			if filepath.Base(req.Path) == "frida-ps" {
				return fridaRunResult{ExitCode: 1, Stderr: "unable to connect to remote frida-server"}
			}
			return defaultFridaRun(req)
		})
		out := p3Execute(t, e, solver.ID, "frida_start", "{\"package_name\":\"com.example.target\"}")
		if !out.IsError || !strings.Contains(out.Output, "not reachable") {
			t.Fatalf("probe failure: %+v", out)
		}
	})

	t.Run("launches a configured frida-server ELF", func(t *testing.T) {
		dir := t.TempDir()
		serverPath := filepath.Join(dir, "frida-server")
		writeFakeELF(t, serverPath, 62)
		runner := newFakeFridaRunner()
		var mu sync.Mutex
		psCalls := 0
		runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
			if filepath.Base(req.Path) == "adb" && fridaArgPresent(req.Args, "ps") {
				mu.Lock()
				psCalls++
				call := psCalls
				mu.Unlock()
				if call == 1 {
					return fridaRunResult{Stdout: "USER PID NAME\nshell 111 fs19\n"}
				}
				return fridaRunResult{Stdout: "USER PID NAME\nroot 4242 fs19\n"}
			}
			return defaultFridaRun(req)
		})
		e, m, solver := newFridaTest(t, runner)
		m.sleep = func(time.Duration) {}
		allowFridaTools(t, e)
		t.Setenv("COBBLE_FRIDA_SERVER", serverPath)

		out := p3Execute(t, e, solver.ID, "frida_start", "{\"package_name\":\"com.example.target\"}")
		if out.IsError {
			t.Fatalf("frida_start launch: %+v", out)
		}
		for _, want := range []string{"server_running: true", "already_running: false", "forward_port: 27042", "frida_server_sha256: "} {
			if !strings.Contains(out.Output, want) {
				t.Fatalf("launch output missing %q:\n%s", want, out.Output)
			}
		}
		var sawKill, sawPush, sawChmod, sawForward, sawLaunch bool
		for _, req := range runner.runRequests() {
			args := req.Args
			if !fridaArgPresent(args, "kill") && !fridaArgPresent(args, "push") && !fridaArgPresent(args, "chmod") && !fridaArgPresent(args, "forward") {
				if launchArg, ok := fridaArgValue(args, "shell"); ok && strings.Contains(launchArg, "nohup") {
					sawLaunch = true
					if !strings.Contains(launchArg, "su -c 'nohup /data/local/tmp/fs19 -l 127.0.0.1:27042") {
						t.Fatalf("unexpected launch command: %s", launchArg)
					}
				}
				continue
			}
			if fridaArgPresent(args, "kill") {
				sawKill = fridaAdjacent(args, "kill", "111")
			}
			if fridaArgPresent(args, "push") {
				sawPush = fridaAdjacent(args, "push", serverPath) && args[len(args)-1] == "/data/local/tmp/fs19"
			}
			if fridaArgPresent(args, "chmod") {
				sawChmod = fridaAdjacent(args, "chmod", "755")
			}
			if fridaArgPresent(args, "forward") {
				sawForward = true
			}
		}
		if !sawKill || !sawPush || !sawChmod || !sawForward || !sawLaunch {
			t.Fatalf("launch sequence incomplete: kill=%v push=%v chmod=%v forward=%v launch=%v", sawKill, sawPush, sawChmod, sawForward, sawLaunch)
		}
	})

	t.Run("server binary errors", func(t *testing.T) {
		runner := newFakeFridaRunner()
		e, m, solver := newFridaTest(t, runner)
		m.sleep = func(time.Duration) {}
		allowFridaTools(t, e)
		runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
			if filepath.Base(req.Path) == "adb" && fridaArgPresent(req.Args, "ps") {
				return fridaRunResult{Stdout: "USER PID NAME\n"}
			}
			return defaultFridaRun(req)
		})
		// no local server configured -> explicit failure.
		out := p3Execute(t, e, solver.ID, "frida_start", "{\"package_name\":\"com.example.target\"}")
		if !out.IsError || !strings.Contains(out.Output, "no local frida-server binary is configured") {
			t.Fatalf("missing server config: %+v", out)
		}

		// architecture mismatch -> explicit failure.
		dir := t.TempDir()
		serverPath := filepath.Join(dir, "frida-server")
		writeFakeELF(t, serverPath, 62)
		t.Setenv("COBBLE_FRIDA_SERVER", serverPath)
		runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
			if filepath.Base(req.Path) == "adb" && fridaArgPresent(req.Args, "ps") {
				return fridaRunResult{Stdout: "USER PID NAME\n"}
			}
			if filepath.Base(req.Path) == "adb" && fridaArgPresent(req.Args, "getprop") {
				return fridaRunResult{Stdout: "arm64-v8a\n"}
			}
			return defaultFridaRun(req)
		})
		out = p3Execute(t, e, solver.ID, "frida_start", "{\"package_name\":\"com.example.target\"}")
		if !out.IsError || !strings.Contains(out.Output, "does not match the connected device ABI") {
			t.Fatalf("arch mismatch: %+v", out)
		}

		// ELF that is not ELF -> explicit failure.
		badPath := filepath.Join(dir, "not-elf")
		if err := os.WriteFile(badPath, []byte("not an elf"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("COBBLE_FRIDA_SERVER", badPath)
		runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
			if filepath.Base(req.Path) == "adb" && fridaArgPresent(req.Args, "ps") {
				return fridaRunResult{Stdout: "USER PID NAME\n"}
			}
			return defaultFridaRun(req)
		})
		out = p3Execute(t, e, solver.ID, "frida_start", "{\"package_name\":\"com.example.target\"}")
		if !out.IsError || !strings.Contains(out.Output, "not an ELF") {
			t.Fatalf("invalid server binary: %+v", out)
		}
	})

	t.Run("server must remain running as root", func(t *testing.T) {
		dir := t.TempDir()
		serverPath := filepath.Join(dir, "frida-server")
		writeFakeELF(t, serverPath, 62)
		runner := newFakeFridaRunner()
		e, m, solver := newFridaTest(t, runner)
		m.sleep = func(time.Duration) {}
		allowFridaTools(t, e)
		t.Setenv("COBBLE_FRIDA_SERVER", serverPath)
		runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
			if filepath.Base(req.Path) == "adb" && fridaArgPresent(req.Args, "ps") {
				return fridaRunResult{Stdout: "USER PID NAME\nshell 111 fs19\n"}
			}
			return defaultFridaRun(req)
		})
		out := p3Execute(t, e, solver.ID, "frida_start", "{\"package_name\":\"com.example.target\"}")
		if !out.IsError || !strings.Contains(out.Output, "did not remain running as root") {
			t.Fatalf("non-root server: %+v", out)
		}
	})

	t.Run("timeouts and version mismatch", func(t *testing.T) {
		runner := newFakeFridaRunner()
		e, _, solver := newFridaTest(t, runner)
		allowFridaTools(t, e)
		runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
			if fridaArgPresent(req.Args, "devices") {
				return fridaRunResult{TimedOut: true, ExitCode: -1}
			}
			return defaultFridaRun(req)
		})
		out := p3Execute(t, e, solver.ID, "frida_start", "{\"package_name\":\"com.example.target\"}")
		if !out.IsError || !strings.Contains(out.Output, "timed out") {
			t.Fatalf("adb timeout: %+v", out)
		}

		runner2 := newFakeFridaRunner()
		e2, _, solver2 := newFridaTest(t, runner2)
		allowFridaTools(t, e2)
		t.Setenv("COBBLE_FRIDA_EXPECTED_VERSION", "16.7.19")
		runner2.setRunFn(func(req fridaRunRequest) fridaRunResult {
			if filepath.Base(req.Path) == "frida" && fridaArgPresent(req.Args, "--version") {
				return fridaRunResult{Stdout: "17.0.0\n"}
			}
			return defaultFridaRun(req)
		})
		out = p3Execute(t, e2, solver2.ID, "frida_start", "{\"package_name\":\"com.example.target\"}")
		if !out.IsError || !strings.Contains(out.Output, "does not match the expected version") {
			t.Fatalf("version mismatch: %+v", out)
		}
	})
}

// ---- templates ----

func writeLockedFridaTemplateDir(t *testing.T, files map[string]string) string {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "frida-templates")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	entries := map[string]fridaTemplateLockEntry{}
	for id, content := range files {
		name := id + ".js"
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		entries[id] = fridaTemplateLockEntry{File: name, SHA256: sha256HexBytes([]byte(content))}
	}
	lock := fridaTemplateLockFile{SchemaVersion: "1.0", Templates: entries}
	raw, err := json.Marshal(lock)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(root+".lock.json", raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestFridaTemplatesCheckoutBuiltinAndLock(t *testing.T) {
	for _, key := range []string{"COBBLE_FRIDA_TEMPLATES_DIR", "COBBLE_FRIDA_TEMPLATES_LOCK", "COBBLE_FRIDA_BIN", "COBBLE_ADB_BIN", "COBBLE_FRIDA_PS_BIN"} {
		t.Setenv(key, "")
	}
	// Checkout templates under control-plane/config are checksum-locked.
	e := phase3Engine(t, nil)
	m := newFridaManager(e)
	reg, err := m.loadTemplates()
	if err != nil {
		t.Fatalf("checkout templates should load: %v", err)
	}
	if script, ok := reg["heartbeat"]; !ok || !strings.Contains(script, "[cobble] heartbeat ready") {
		t.Fatalf("checkout heartbeat template missing: %v", reg.ids())
	}
	if script, ok := reg["java_smoke"]; !ok || !strings.Contains(script, "cobble.java_smoke") || !strings.Contains(script, "ActivityThread") {
		t.Fatalf("checkout java_smoke template missing: %v", reg.ids())
	}

	// Without checkout templates the built-in defaults are used.
	e2 := testEngine(t, func(c *Config) { c.RepoRoot = t.TempDir() })
	defer e2.Close()
	m2 := newFridaManager(e2)
	reg2, err := m2.loadTemplates()
	if err != nil {
		t.Fatalf("builtin templates: %v", err)
	}
	if len(reg2) != 2 || reg2["heartbeat"] != fridaHeartbeatScript || reg2["java_smoke"] != fridaBuiltinSmokeJS {
		t.Fatalf("builtin templates mismatch: ids=%v", reg2.ids())
	}

	// A locked custom template directory overrides built-ins and only allows
	// template ids present in the lock file.
	root := writeLockedFridaTemplateDir(t, map[string]string{
		"custom":     "console.log('custom-template');\n",
		"java_smoke": "send({type:'cobble.java_smoke'});\n",
	})
	runner := newFakeFridaRunner()
	e3, m3, solver := newFridaTest(t, runner)
	allowFridaTools(t, e3)
	m3.templatesDir = root
	out := p3Execute(t, e3, solver.ID, "frida_spawn_template", "{\"package_name\":\"com.example.target\",\"template_id\":\"custom\"}")
	if out.IsError || !strings.Contains(out.Output, "template_id: custom") {
		t.Fatalf("custom template spawn: %+v", out)
	}
	args := runner.startRequests()[0].Args
	if script, ok := fridaArgValue(args, "-e"); !ok || script != "console.log('custom-template');\n" {
		t.Fatalf("custom template script not used: %q", script)
	}
	if res := p3Execute(t, e3, solver.ID, "frida_stop", fridaJSONSessionID(fridaSessionIDFromOutput(t, out.Output))); res.IsError {
		t.Fatalf("stop custom session: %+v", res)
	}
	heartbeat := p3Execute(t, e3, solver.ID, "frida_spawn_template", "{\"package_name\":\"com.example.target\",\"template_id\":\"heartbeat\"}")
	if !heartbeat.IsError || !strings.Contains(heartbeat.Output, "not in the allowlist") {
		t.Fatalf("template absent from custom lock must be refused: %+v", heartbeat)
	}

	// Tampered template content is rejected by checksum verification.
	tampered := writeLockedFridaTemplateDir(t, map[string]string{"custom": "console.log('v1');\n"})
	if err := os.WriteFile(filepath.Join(tampered, "custom.js"), []byte("console.log('tampered');\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m3.templatesDir = tampered
	if _, err := m3.loadTemplates(); err == nil || !strings.Contains(err.Error(), "checksum does not match") {
		t.Fatalf("tampered template must fail checksum validation: %v", err)
	}

	// Missing or malformed lock files fail closed.
	m3.templatesDir = t.TempDir()
	if _, err := m3.loadTemplates(); err == nil || !strings.Contains(err.Error(), "lock could not be read") {
		t.Fatalf("missing lock must fail closed: %v", err)
	}
	badRoot := filepath.Join(t.TempDir(), "frida-templates")
	if err := os.MkdirAll(badRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badRoot+".lock.json", []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	m3.templatesDir = badRoot
	if _, err := m3.loadTemplates(); err == nil || !strings.Contains(err.Error(), "invalid JSON") {
		t.Fatalf("malformed lock must fail closed: %v", err)
	}

	// Path-like template ids are rejected before any file access.
	m3.templatesDir = root
	bad := p3Execute(t, e3, solver.ID, "frida_spawn_template", "{\"package_name\":\"com.example.target\",\"template_id\":\"../escape\"}")
	if !bad.IsError || !strings.Contains(bad.Output, "invalid template_id") {
		t.Fatalf("invalid template id: %+v", bad)
	}
}

// ---- java smoke ----

func TestFridaJavaSmokeChecksAndParsing(t *testing.T) {
	newSmokeRunner := func(smoke fridaRunResult) *fakeFridaRunner {
		runner := newFakeFridaRunner()
		runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
			if filepath.Base(req.Path) == "frida" && fridaArgPresent(req.Args, "-e") {
				return smoke
			}
			return defaultFridaRun(req)
		})
		return runner
	}

	t.Run("attach success and marker/pid parsing", func(t *testing.T) {
		runner := newSmokeRunner(fridaRunResult{Stdout: "message: {\"type\":\"cobble.java_smoke\",\"pid\":4321,\"arch\":\"x86_64\",\"package_name\":\"com.example.target\"}\n"})
		runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
			if filepath.Base(req.Path) == "frida-ps" {
				return fridaRunResult{Stdout: "[{\"pid\":4321,\"name\":\"Target\",\"identifier\":\"com.example.target\"}]"}
			}
			if filepath.Base(req.Path) == "frida" && fridaArgPresent(req.Args, "-e") {
				return fridaRunResult{Stdout: "message: {\"type\":\"cobble.java_smoke\",\"pid\":4321,\"arch\":\"x86_64\",\"package_name\":\"com.example.target\"}\n"}
			}
			return defaultFridaRun(req)
		})
		e, m, solver := newFridaTest(t, runner)
		allowFridaTools(t, e)
		out := p3Execute(t, e, solver.ID, "frida_java_smoke", "{\"package_name\":\"com.example.target\"}")
		if out.IsError {
			t.Fatalf("java smoke attach: %+v", out)
		}
		for _, want := range []string{
			"summary: Java smoke passed for com.example.target", "mode: attach", "package_name: com.example.target",
			"serial: emulator-5554", "target_pid: 4321", "smoke_marker: cobble.java_smoke",
		} {
			if !strings.Contains(out.Output, want) {
				t.Fatalf("smoke output missing %q:\n%s", want, out.Output)
			}
		}
		if extractEvidenceID(out.Output) == "" {
			t.Fatalf("successful java_smoke must create t evidence:\n%s", out.Output)
		}
		var smokeReq *fridaRunRequest
		for _, req := range runner.runRequests() {
			if filepath.Base(req.Path) == "frida" && fridaArgPresent(req.Args, "-e") {
				r := req
				smokeReq = &r
			}
		}
		if smokeReq == nil {
			t.Fatalf("no frida smoke invocation recorded")
		}
		args := smokeReq.Args
		if v, ok := fridaArgValue(args, "-H"); !ok || v != "127.0.0.1:27042" {
			t.Fatalf("smoke missing -H: %v", args)
		}
		if !fridaArgPresent(args, "-q") {
			t.Fatalf("smoke must pass -q: %v", args)
		}
		if v, ok := fridaArgValue(args, "-t"); !ok || v != "2.0" {
			t.Fatalf("smoke must pass -t <seconds>: %v", args)
		}
		if v, ok := fridaArgValue(args, "-p"); !ok || v != "4321" {
			t.Fatalf("attach smoke must pass -p <pid>: %v", args)
		}
		if script, ok := fridaArgValue(args, "-e"); !ok || !strings.Contains(script, "cobble.java_smoke") || !strings.Contains(script, "ActivityThread") {
			t.Fatalf("smoke must use locked java_smoke template: %v", args)
		}
		if !fridaArgPresent(args, "--exit-on-error") || !fridaArgPresent(args, "--no-auto-reload") {
			t.Fatalf("smoke missing flags: %v", args)
		}
		if runner.startCount() != 0 || len(m.sessions) != 0 {
			t.Fatalf("java_smoke must not register a managed session")
		}
	})

	t.Run("spawn mode uses -f and parses pid", func(t *testing.T) {
		runner := newSmokeRunner(fridaRunResult{Stdout: "message: {'type':'cobble.java_smoke','pid': 5555}\n"})
		e, _, solver := newFridaTest(t, runner)
		allowFridaTools(t, e)
		out := p3Execute(t, e, solver.ID, "frida_java_smoke", "{\"package_name\":\"com.example.target\",\"mode\":\"spawn\"}")
		if out.IsError || !strings.Contains(out.Output, "mode: spawn") || !strings.Contains(out.Output, "target_pid: 5555") {
			t.Fatalf("smoke spawn: %+v", out)
		}
		var args []string
		for _, req := range runner.runRequests() {
			if filepath.Base(req.Path) == "frida" && fridaArgPresent(req.Args, "-e") {
				args = req.Args
			}
		}
		if v, ok := fridaArgValue(args, "-f"); !ok || v != "com.example.target" {
			t.Fatalf("spawn smoke must pass -f package: %v", args)
		}
		if !fridaArgPresent(args, "--kill-on-exit") || fridaArgPresent(args, "-p") {
			t.Fatalf("spawn smoke flags: %v", args)
		}
	})

	t.Run("failures are explicit", func(t *testing.T) {
		cases := []struct {
			name  string
			smoke fridaRunResult
			apps  string
			want  string
		}{
			{"missing marker", fridaRunResult{Stdout: "hello\n"}, "", "did not report its expected marker"},
			{"nonzero exit", fridaRunResult{ExitCode: 2, Stderr: "script error"}, "", "process failed"},
			{"timeout", fridaRunResult{TimedOut: true, ExitCode: -1}, "", "timed out"},
			{"package not running", fridaRunResult{Stdout: "cobble.java_smoke"}, "[{\"pid\":1,\"name\":\"Other\",\"identifier\":\"com.other.app\"}]", "not running"},
		}
		for _, tc := range cases {
			runner := newSmokeRunner(tc.smoke)
			if tc.apps != "" {
				runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
					if filepath.Base(req.Path) == "frida-ps" {
						return fridaRunResult{Stdout: tc.apps}
					}
					if filepath.Base(req.Path) == "frida" && fridaArgPresent(req.Args, "-e") {
						return tc.smoke
					}
					return defaultFridaRun(req)
				})
			}
			e, _, solver := newFridaTest(t, runner)
			allowFridaTools(t, e)
			out := p3Execute(t, e, solver.ID, "frida_java_smoke", "{\"package_name\":\"com.example.target\"}")
			if !out.IsError || !strings.Contains(out.Output, tc.want) {
				t.Fatalf("%s: want %q in %+v", tc.name, tc.want, out)
			}
			// Failed runs are recorded as research observations but marked
			// is_error so they can never be cited as success evidence.
			if obs := fridaObservations(t, e, solver.ID, "frida_java_smoke"); len(obs) > 0 {
				for _, item := range obs {
					if !item.IsError {
						t.Fatalf("%s: failed smoke observation must be marked is_error: %+v", tc.name, item)
					}
				}
			}
		}
	})

	t.Run("validation and dependencies", func(t *testing.T) {
		runner := newSmokeRunner(fridaRunResult{Stdout: "cobble.java_smoke"})
		e, _, solver := newFridaTest(t, runner)
		allowFridaTools(t, e)
		bad := p3Execute(t, e, solver.ID, "frida_java_smoke", "{\"package_name\":\"com.example.target\",\"mode\":\"bogus\"}")
		if !bad.IsError || !strings.Contains(bad.Output, "invalid mode") {
			t.Fatalf("invalid smoke mode: %+v", bad)
		}
		if runner.runCount() != 0 {
			t.Fatalf("invalid mode must not invoke external commands")
		}
		runner.lookPaths = map[string]string{}
		missing := p3Execute(t, e, solver.ID, "frida_java_smoke", "{\"package_name\":\"com.example.target\"}")
		if !missing.IsError || !strings.Contains(missing.Output, "dependency missing") {
			t.Fatalf("smoke missing deps: %+v", missing)
		}
	})
}

// ---- errors, concurrency, isolation ----

func brokerExecute(e *Engine, sessionID, tool, input string) (ToolOutcome, error) {
	return e.broker.Execute(context.Background(), ToolCall{
		SessionID: sessionID, RunID: "run-frida-test", TurnID: "turn-frida-test",
		ToolUseID: newID("use"), ToolName: tool, Input: json.RawMessage(input),
	})
}

func TestFridaSessionErrorsConflictsAndConcurrency(t *testing.T) {
	runner := newFakeFridaRunner()
	e, m, solver := newFridaTest(t, runner)
	allowFridaTools(t, e)

	// session id validation.
	for _, bad := range []string{"", "fs_short", "FS_0123456789abcdef0123456789abcdef", "fs_ZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZ"} {
		out := p3Execute(t, e, solver.ID, "frida_session", fridaJSONSessionID(bad))
		if !out.IsError || !strings.Contains(out.Output, "invalid session_id") {
			t.Fatalf("invalid session id %q: %+v", bad, out)
		}
		out = p3Execute(t, e, solver.ID, "frida_stop", fridaJSONSessionID(bad))
		if !out.IsError || !strings.Contains(out.Output, "invalid session_id") {
			t.Fatalf("invalid stop session id %q: %+v", bad, out)
		}
	}
	missingID := "fs_0123456789abcdef0123456789abcdef"
	for _, tool := range []string{"frida_session", "frida_stop"} {
		out := p3Execute(t, e, solver.ID, tool, fridaJSONSessionID(missingID))
		if !out.IsError || !strings.Contains(out.Output, "not found") {
			t.Fatalf("%s unknown session: %+v", tool, out)
		}
	}

	// Unreachable server / invalid JSON fail explicitly and release the device
	// reservation so a later healthy call can proceed.
	runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
		if filepath.Base(req.Path) == "frida-ps" {
			return fridaRunResult{ExitCode: 1, Stderr: "unable to connect"}
		}
		return defaultFridaRun(req)
	})
	out := p3Execute(t, e, solver.ID, "frida_spawn", "{\"package_name\":\"com.example.target\"}")
	if !out.IsError || !strings.Contains(out.Output, "not reachable") || runner.startCount() != 0 {
		t.Fatalf("unreachable server spawn: %+v", out)
	}
	runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
		if filepath.Base(req.Path) == "frida-ps" {
			return fridaRunResult{Stdout: "not-json"}
		}
		return defaultFridaRun(req)
	})
	out = p3Execute(t, e, solver.ID, "frida_spawn", "{\"package_name\":\"com.example.target\"}")
	if !out.IsError || !strings.Contains(out.Output, "invalid JSON") {
		t.Fatalf("invalid frida-ps JSON: %+v", out)
	}
	runner.setRunFn(defaultFridaRun)

	// Process exits before becoming ready -> explicit failure, no leaked
	// reservation/log and no registered session.
	runner.setStartFn(func(req fridaRunRequest) (fridaProcess, error) {
		proc := newFakeFridaProcess(7001)
		proc.exit(3)
		return proc, nil
	})
	out = p3Execute(t, e, solver.ID, "frida_spawn", "{\"package_name\":\"com.example.target\"}")
	if !out.IsError || !strings.Contains(out.Output, "exited before becoming ready") || !strings.Contains(out.Output, "exit 3") {
		t.Fatalf("early exit: %+v", out)
	}
	if len(m.sessions) != 0 || len(m.starting) != 0 {
		t.Fatalf("early exit leaked session state: sessions=%d starting=%d", len(m.sessions), len(m.starting))
	}

	// Start failure -> explicit failure and retry succeeds.
	runner.setStartFn(func(req fridaRunRequest) (fridaProcess, error) {
		return nil, errors.New("exec format error")
	})
	out = p3Execute(t, e, solver.ID, "frida_spawn", "{\"package_name\":\"com.example.target\"}")
	if !out.IsError || !strings.Contains(out.Output, "cannot start Frida CLI session") {
		t.Fatalf("start failure: %+v", out)
	}
	runner.setStartFn(nil)
	retry := p3Execute(t, e, solver.ID, "frida_spawn", "{\"package_name\":\"com.example.target\"}")
	if retry.IsError {
		t.Fatalf("retry after failed start: %+v", retry)
	}
	retryID := fridaSessionIDFromOutput(t, retry.Output)
	if res := p3Execute(t, e, solver.ID, "frida_stop", fridaJSONSessionID(retryID)); res.IsError {
		t.Fatalf("stop retry session: %+v", res)
	}

	// Concurrent starts for the same agent session/serial must not create two
	// processes: either one wins and the other reuses it, or the loser gets an
	// explicit conflict.
	var procsMu sync.Mutex
	nextPID := 9100
	runner.setStartFn(func(req fridaRunRequest) (fridaProcess, error) {
		procsMu.Lock()
		defer procsMu.Unlock()
		p := newFakeFridaProcess(nextPID)
		nextPID++
		return p, nil
	})
	before := runner.startCount()
	var wg sync.WaitGroup
	results := make([]toolExecResult, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			out, err := brokerExecute(e, solver.ID, "frida_spawn", "{\"package_name\":\"com.example.target\"}")
			results[idx] = toolExecResult{out: out, err: err}
		}(i)
	}
	wg.Wait()
	if runner.startCount()-before != 1 {
		t.Fatalf("concurrent same-serial spawn started %d processes, want 1", runner.startCount()-before)
	}
	successes, reuses, conflicts := 0, 0, 0
	winnerID := ""
	for _, r := range results {
		if r.err != nil {
			t.Fatalf("concurrent spawn error: %v", r.err)
		}
		if r.out.IsError {
			if strings.Contains(r.out.Output, "conflict") {
				conflicts++
				continue
			}
			t.Fatalf("unexpected concurrent spawn failure: %+v", r.out)
		}
		successes++
		if strings.Contains(r.out.Output, "reused: true") {
			reuses++
		} else {
			winnerID = fridaSessionIDFromOutput(t, r.out.Output)
		}
	}
	if successes < 1 || (reuses == 0 && conflicts == 0) {
		t.Fatalf("unexpected concurrent outcomes: successes=%d reuses=%d conflicts=%d", successes, reuses, conflicts)
	}
	if len(m.sessions) != 1 {
		t.Fatalf("expected exactly one live session after concurrent spawn, got %d", len(m.sessions))
	}
	if winnerID == "" {
		for id := range m.sessions {
			winnerID = id
		}
	}
	if res := p3Execute(t, e, solver.ID, "frida_stop", fridaJSONSessionID(winnerID)); res.IsError {
		t.Fatalf("stop concurrent winner: %+v", res)
	}

	// Different serials from different agent sessions may run concurrently and
	// remain isolated from each other.
	runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
		if filepath.Base(req.Path) == "adb" && fridaArgPresent(req.Args, "devices") {
			return fridaRunResult{Stdout: "List of devices attached\nemulator-5554\tdevice\nemulator-5556\tdevice\n"}
		}
		return defaultFridaRun(req)
	})
	runner.setStartFn(func(req fridaRunRequest) (fridaProcess, error) {
		procsMu.Lock()
		defer procsMu.Unlock()
		p := newFakeFridaProcess(nextPID)
		nextPID++
		return p, nil
	})
	solverA := newFridaSolver(t, e, "frida concurrency A")
	solverB := newFridaSolver(t, e, "frida concurrency B")
	type pair struct {
		id  string
		err error
		out ToolOutcome
	}
	pairs := make([]pair, 2)
	inputs := []string{
		"{\"package_name\":\"com.example.target\",\"serial\":\"emulator-5554\"}",
		"{\"package_name\":\"com.example.target\",\"serial\":\"emulator-5556\"}",
	}
	sessions := []string{solverA.ID, solverB.ID}
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			out, err := brokerExecute(e, sessions[idx], "frida_spawn", inputs[idx])
			pairs[idx] = pair{err: err, out: out}
		}(i)
	}
	wg.Wait()
	var aID, bID string
	for i, p := range pairs {
		if p.err != nil || p.out.IsError {
			t.Fatalf("concurrent different-serial spawn %d: out=%+v err=%v", i, p.out, p.err)
		}
		id := fridaSessionIDFromOutput(t, p.out.Output)
		if i == 0 {
			aID = id
		} else {
			bID = id
		}
	}
	if aID == bID {
		t.Fatalf("different serials must create distinct sessions")
	}
	// cross-session visibility is still blocked.
	if out := p3Execute(t, e, solverA.ID, "frida_session", fridaJSONSessionID(bID)); !out.IsError || !strings.Contains(out.Output, "not found") {
		t.Fatalf("A must not read B session: %+v", out)
	}
	if out := p3Execute(t, e, solverB.ID, "frida_session", fridaJSONSessionID(aID)); !out.IsError || !strings.Contains(out.Output, "not found") {
		t.Fatalf("B must not read A session: %+v", out)
	}
	if res := p3Execute(t, e, solverA.ID, "frida_stop", fridaJSONSessionID(aID)); res.IsError {
		t.Fatalf("stop A: %+v", res)
	}
	if res := p3Execute(t, e, solverB.ID, "frida_stop", fridaJSONSessionID(bID)); res.IsError {
		t.Fatalf("stop B: %+v", res)
	}
}

// ---- bounded output and logs ----

func TestFridaSessionOutputBoundsLogAndCleanup(t *testing.T) {
	runner := newFakeFridaRunner()
	proc := newFakeFridaProcess(9200)
	proc.setOutput(strings.Repeat("A", 4096)+"TAIL-MARKER", false)
	runner.setStartFn(func(req fridaRunRequest) (fridaProcess, error) { return proc, nil })
	e, m, solver := newFridaTest(t, runner)
	m.maxOutput = 256
	allowFridaTools(t, e)

	out := p3Execute(t, e, solver.ID, "frida_spawn", "{\"package_name\":\"com.example.target\"}")
	if out.IsError {
		t.Fatalf("spawn for truncation test: %+v", out)
	}
	id := fridaSessionIDFromOutput(t, out.Output)
	query := p3Execute(t, e, solver.ID, "frida_session", fridaJSONSessionID(id))
	if query.IsError {
		t.Fatalf("session query: %+v", query)
	}
	if !strings.Contains(query.Output, "output_truncated: true") || !strings.Contains(query.Output, "[truncated]") || !strings.Contains(query.Output, "TAIL-MARKER") {
		t.Fatalf("session output was not bounded/flagged:\n%s", query.Output)
	}
	if len(query.Output) > 4096 {
		t.Fatalf("bounded session output too large: %d bytes", len(query.Output))
	}

	// The Frida -o log file is read back for session queries; oversized logs are
	// bounded and flagged, and removed when the session stops.
	m.mu.Lock()
	sess := m.sessions[id]
	logPath := sess.logPath
	m.mu.Unlock()
	if err := os.WriteFile(logPath, []byte(strings.Repeat("L", 900)+"LOG-TAIL-MARKER"), 0o644); err != nil {
		t.Fatal(err)
	}
	withLog := p3Execute(t, e, solver.ID, "frida_session", fridaJSONSessionID(id))
	if withLog.IsError || !strings.Contains(withLog.Output, "log_truncated: true") || !strings.Contains(withLog.Output, "LOG-TAIL-MARKER") || !strings.Contains(withLog.Output, "log:") {
		t.Fatalf("log read/truncation: %+v", withLog)
	}
	stop := p3Execute(t, e, solver.ID, "frida_stop", fridaJSONSessionID(id))
	if stop.IsError || !strings.Contains(stop.Output, "status: stopped") || !strings.Contains(stop.Output, "LOG-TAIL-MARKER") {
		t.Fatalf("stop snapshot must retain bounded log output: %+v", stop)
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("session log must be removed on stop (err=%v)", err)
	}
	// Unrelated output files must never be deleted.
	after := p3Execute(t, e, solver.ID, "frida_session", fridaJSONSessionID(id))
	if after.IsError || !strings.Contains(after.Output, "status: stopped") || !strings.Contains(after.Output, "LOG-TAIL-MARKER") {
		t.Fatalf("stopped snapshot: %+v", after)
	}
}

// ---- cleanup on run end/cancel/drain and engine close ----

func TestFridaCleanupOnSessionEndAndEngineClose(t *testing.T) {
	runner := newFakeFridaRunner()
	runner.setRunFn(func(req fridaRunRequest) fridaRunResult {
		if filepath.Base(req.Path) == "adb" && fridaArgPresent(req.Args, "devices") {
			return fridaRunResult{Stdout: "List of devices attached\nemulator-5554\tdevice\nemulator-5556\tdevice\n"}
		}
		return defaultFridaRun(req)
	})
	var mu sync.Mutex
	nextPID := 9300
	procs := map[int]*fakeFridaProcess{}
	runner.setStartFn(func(req fridaRunRequest) (fridaProcess, error) {
		mu.Lock()
		defer mu.Unlock()
		p := newFakeFridaProcess(nextPID)
		procs[nextPID] = p
		nextPID++
		return p, nil
	})
	e, m, solverA := newFridaTest(t, runner)
	allowFridaTools(t, e)
	solverB := newFridaSolver(t, e, "frida cleanup B")

	aOut := p3Execute(t, e, solverA.ID, "frida_spawn", "{\"package_name\":\"com.example.target\",\"serial\":\"emulator-5554\"}")
	bOut := p3Execute(t, e, solverB.ID, "frida_spawn", "{\"package_name\":\"com.example.target\",\"serial\":\"emulator-5556\"}")
	if aOut.IsError || bOut.IsError {
		t.Fatalf("setup spawns: A=%+v B=%+v", aOut, bOut)
	}
	aID := fridaSessionIDFromOutput(t, aOut.Output)
	bID := fridaSessionIDFromOutput(t, bOut.Output)

	// Session end/cancel/root-drain cleanup hook stops only that agent session.
	e.eco.cleanupSession(solverA.ID)
	if procs[9300].Running() {
		t.Fatalf("cleanupSession must stop the session owned by the agent session")
	}
	if !procs[9301].Running() {
		t.Fatalf("cleanupSession must not stop another agent session's Frida process")
	}
	if q := p3Execute(t, e, solverA.ID, "frida_session", fridaJSONSessionID(aID)); q.IsError || !strings.Contains(q.Output, "status: stopped") {
		t.Fatalf("session query after session cleanup: %+v", q)
	}
	if q := p3Execute(t, e, solverB.ID, "frida_session", fridaJSONSessionID(bID)); q.IsError || !strings.Contains(q.Output, "status: running") {
		t.Fatalf("other session must remain running: %+v", q)
	}

	// Engine.Close stops every remaining managed process.
	e.Close()
	if procs[9301].Running() {
		t.Fatalf("Engine.Close must stop remaining Frida sessions")
	}
	m.mu.Lock()
	live := len(m.sessions)
	m.mu.Unlock()
	if live != 0 {
		t.Fatalf("managed sessions remain after Engine.Close: %d", live)
	}
	if q := p3Execute(t, e, solverB.ID, "frida_session", fridaJSONSessionID(bID)); q.IsError || !strings.Contains(q.Output, "status: stopped") {
		t.Fatalf("session query after Engine.Close: %+v", q)
	}
}

// ---- real exec-runner path: fake CLI scripts, process groups, no orphans ----

func writeFakeFridaCLIs(t *testing.T) (adbPath, fridaPath, psPath string) {
	t.Helper()
	dir := t.TempDir()
	adbScript := "#!/bin/sh\n" +
		"case \"$*\" in\n" +
		"  *\"devices -l\"*) printf 'List of devices attached\\nemulator-5554\\tdevice\\n' ;;\n" +
		"  *\"pm list packages\"*) printf 'package:com.example.target\\n' ;;\n" +
		"  *) printf 'ok\\n' ;;\n" +
		"esac\n"
	fridaScript := "#!/bin/sh\n" +
		"if [ \"$1\" = \"--version\" ]; then\n" +
		"  echo 16.7.19\n" +
		"  exit 0\n" +
		"fi\n" +
		"log=\"\"\n" +
		"prev=\"\"\n" +
		"for arg in \"$@\"; do\n" +
		"  if [ \"$prev\" = \"-o\" ]; then log=\"$arg\"; fi\n" +
		"  prev=\"$arg\"\n" +
		"done\n" +
		"echo $$ > frida-pid\n" +
		"sleep 300 &\n" +
		"echo $! > frida-child-pid\n" +
		"if [ -n \"$log\" ]; then printf '[cobble] heartbeat ready\\n' > \"$log\"; fi\n" +
		"printf '[fake-frida] started\\n'\n" +
		"while true; do sleep 0.2; done\n"
	psScript := "#!/bin/sh\n" +
		"printf '[{\"pid\": 100, \"name\": \"Fake\", \"identifier\": \"com.example.target\"}]\\n'\n"
	adbPath = filepath.Join(dir, "adb")
	fridaPath = filepath.Join(dir, "frida")
	psPath = filepath.Join(dir, "frida-ps")
	for name, body := range map[string]string{adbPath: adbScript, fridaPath: fridaScript, psPath: psScript} {
		if err := os.WriteFile(name, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return adbPath, fridaPath, psPath
}

func readPIDFile(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			var pid int
			if _, scanErr := fmt.Sscanf(strings.TrimSpace(string(data)), "%d", &pid); scanErr == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("pid file %s was not written", path)
	return 0
}

func waitForProcessGroupGone(t *testing.T, pgid int, what string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if syscall.Kill(-pgid, 0) != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s: process group %d is still alive (orphan process)", what, pgid)
}

func TestFridaRealCLIScriptsStopAndCloseLeaveNoOrphans(t *testing.T) {
	adbPath, fridaPath, psPath := writeFakeFridaCLIs(t)
	t.Setenv("COBBLE_ADB_BIN", adbPath)
	t.Setenv("COBBLE_FRIDA_BIN", fridaPath)
	t.Setenv("COBBLE_FRIDA_PS_BIN", psPath)
	for _, key := range []string{"COBBLE_FRIDA_SERVER", "COBBLE_FRIDA_SERVER_BIN", "COBBLE_FRIDA_EXPECTED_VERSION", "COBBLE_FRIDA_TEMPLATES_DIR", "COBBLE_FRIDA_TEMPLATES_LOCK"} {
		t.Setenv(key, "")
	}
	e := phase3Engine(t, nil)
	m := e.eco.frida
	m.runner = execFridaRunner{}
	m.tmpDir = t.TempDir()
	m.readyTimeout = 40 * time.Millisecond
	m.pollInterval = 5 * time.Millisecond
	m.cmdTimeout = 3 * time.Second
	m.smokeTimeout = 3 * time.Second
	m.stopGrace = 500 * time.Millisecond
	m.maxOutput = 64 * 1024
	allowFridaTools(t, e)
	solver := newFridaSolver(t, e, "frida real cli")

	// 1) spawn a real process group, query output+log, then stop it.
	out := p3Execute(t, e, solver.ID, "frida_spawn", "{\"package_name\":\"com.example.target\"}")
	if out.IsError {
		t.Fatalf("real fake-CLI spawn: %+v", out)
	}
	id := fridaSessionIDFromOutput(t, out.Output)
	ws := filepath.Join(e.sessionDir(solver.ID), "workspace")
	pid := readPIDFile(t, filepath.Join(ws, "frida-pid"))
	childPID := readPIDFile(t, filepath.Join(ws, "frida-child-pid"))
	if syscall.Kill(-pid, 0) != nil {
		t.Fatalf("expected live process group %d right after spawn", pid)
	}
	// session query shows process output and the -o log written by the script.
	waitFor(t, 3*time.Second, "fake frida output and log to be observable", func() bool {
		q := p3Execute(t, e, solver.ID, "frida_session", fridaJSONSessionID(id))
		return !q.IsError && strings.Contains(q.Output, "[fake-frida] started") && strings.Contains(q.Output, "[cobble] heartbeat ready")
	})
	stop := p3Execute(t, e, solver.ID, "frida_stop", fridaJSONSessionID(id))
	if stop.IsError || !strings.Contains(stop.Output, "status: stopped") {
		t.Fatalf("real fake-CLI stop: %+v", stop)
	}
	waitForProcessGroupGone(t, pid, "frida_stop")
	waitFor(t, 3*time.Second, "child sleep process to exit", func() bool { return syscall.Kill(childPID, 0) != nil })

	// 2) a second session is killed by Engine.Close (shutdown/drain path).
	for _, name := range []string{"frida-pid", "frida-child-pid"} {
		_ = os.Remove(filepath.Join(ws, name))
	}
	out2 := p3Execute(t, e, solver.ID, "frida_spawn", "{\"package_name\":\"com.example.target\"}")
	if out2.IsError {
		t.Fatalf("second real fake-CLI spawn: %+v", out2)
	}
	pid2 := readPIDFile(t, filepath.Join(ws, "frida-pid"))
	childPID2 := readPIDFile(t, filepath.Join(ws, "frida-child-pid"))
	if syscall.Kill(-pid2, 0) != nil {
		t.Fatalf("expected live process group %d for second spawn", pid2)
	}
	e.Close()
	waitForProcessGroupGone(t, pid2, "Engine.Close")
	waitFor(t, 3*time.Second, "second child sleep process to exit", func() bool { return syscall.Kill(childPID2, 0) != nil })
}

// ---- governance: policy, roles, approval, evidence, t observation ----

func TestFridaGovernancePolicyRolesApprovalAndEvidence(t *testing.T) {
	runner := newFakeFridaRunner()
	e, m, solver := newFridaTest(t, runner)
	triage, err := e.CreateSessionWithRole("frida triage", "fake", "triage")
	if err != nil {
		t.Fatal(err)
	}
	command, err := e.CreateSessionWithRole("frida command", "fake", "command")
	if err != nil {
		t.Fatal(err)
	}

	// Role visibility: command/solver see all Frida tools, triage sees none.
	fridaTools := []string{"frida_start", "frida_spawn", "frida_spawn_template", "frida_attach", "frida_stop", "frida_session", "frida_java_smoke"}
	solverTools := BuildTools(e.broker, solver.ID, "r", "t", "l", "solver")
	commandTools := BuildTools(e.broker, command.ID, "r", "t", "l", "command")
	triageTools := BuildTools(e.broker, triage.ID, "r", "t", "l", "triage")
	for _, name := range fridaTools {
		if !hasTool(solverTools, name) || !hasTool(commandTools, name) {
			t.Fatalf("command/solver should see %s", name)
		}
		if hasTool(triageTools, name) {
			t.Fatalf("triage must not see %s", name)
		}
	}
	// Read tool is allowed; write tools ask with high risk. Triage is denied.
	readDec := e.broker.policy(t.Context(), ToolCall{SessionID: solver.ID, ToolName: "frida_session", Input: json.RawMessage(fridaJSONSessionID(missingOneFridaSessionID()))}, solver)
	if readDec.Approval || readDec.Deny != "" || readDec.Risk != "low" {
		t.Fatalf("frida_session should be a low-risk read: %+v", readDec)
	}
	for _, name := range []string{"frida_start", "frida_spawn", "frida_spawn_template", "frida_attach", "frida_stop", "frida_java_smoke"} {
		dec := e.broker.policy(t.Context(), ToolCall{SessionID: solver.ID, ToolName: name, Input: json.RawMessage("{\"package_name\":\"com.example.target\",\"session_id\":\"fs_0123456789abcdef0123456789abcdef\"}")}, solver)
		if !dec.Approval || dec.Risk != "high" || dec.Deny != "" {
			t.Fatalf("%s should require approval by default: %+v", name, dec)
		}
		denied := e.broker.policy(t.Context(), ToolCall{SessionID: triage.ID, ToolName: name, Input: json.RawMessage("{\"package_name\":\"com.example.target\"}")}, triage)
		if denied.Deny == "" || !strings.Contains(denied.Deny, "not authorized") {
			t.Fatalf("triage %s should be role-denied: %+v", name, denied)
		}
	}
	// Device contracts remain intact.
	for _, tc := range []struct {
		tool   string
		ask    bool
		triage bool
	}{
		{"frida_preflight", false, false},
		{"device_info", false, false},
		{"device_install", true, true},
	} {
		dec := e.broker.policy(t.Context(), ToolCall{SessionID: solver.ID, ToolName: tc.tool, Input: json.RawMessage("{}")}, solver)
		if dec.Approval != tc.ask || dec.Deny != "" {
			t.Fatalf("%s policy changed: %+v", tc.tool, dec)
		}
		tg := e.broker.policy(t.Context(), ToolCall{SessionID: triage.ID, ToolName: tc.tool, Input: json.RawMessage("{}")}, triage)
		if tc.triage && tg.Deny == "" {
			t.Fatalf("triage %s should remain denied: %+v", tc.tool, tg)
		}
	}

	// Default (no allow rule): approval is requested; rejecting must never start
	// a process, register a session or create a t observation.
	beforeT := countFridaObservations(t, e, solver.ID, "frida_spawn")
	ch := make(chan toolExecResult, 1)
	go func() {
		out, err := brokerExecute(e, solver.ID, "frida_spawn", "{\"package_name\":\"com.example.target\"}")
		ch <- toolExecResult{out: out, err: err}
	}()
	var approval blackboard.AgentApproval
	waitFor(t, 5*time.Second, "pending frida_spawn approval", func() bool {
		list, _ := e.board.ListAgentApprovals(solver.ID, 20)
		for _, a := range list {
			if a.Status == "pending" && a.ToolName == "frida_spawn" {
				approval = a
				return true
			}
		}
		return false
	})
	if approval.Risk != "high" || approval.InputSHA256 == "" || !strings.Contains(approval.DetailJSON, "script_snapshot") {
		t.Fatalf("approval detail missing governance fields: %+v", approval)
	}
	if _, err := e.DecideApproval(approval.ID, "reject", "tester", "not needed"); err != nil {
		t.Fatal(err)
	}
	rejected := <-ch
	if rejected.err != nil {
		t.Fatalf("rejected call transport error: %v", rejected.err)
	}
	if rejected.out.Status != "denied" || !rejected.out.IsError || !strings.Contains(rejected.out.Output, "approval rejected") {
		t.Fatalf("rejected frida_spawn outcome: %+v", rejected.out)
	}
	if extractEvidenceID(rejected.out.Output) != "" {
		t.Fatalf("rejected call must not create t evidence:\n%s", rejected.out.Output)
	}
	if countFridaObservations(t, e, solver.ID, "frida_spawn") != beforeT {
		t.Fatalf("rejected call created a research observation")
	}
	if runner.startCount() != 0 || len(m.sessions) != 0 {
		t.Fatalf("rejected call must not start a Frida process (starts=%d sessions=%d)", runner.startCount(), len(m.sessions))
	}

	// Approving runs the real governed path and creates a t observation for the
	// success; a subsequent read (allow) also creates one.
	ch2 := make(chan toolExecResult, 1)
	go func() {
		out, err := brokerExecute(e, solver.ID, "frida_spawn", "{\"package_name\":\"com.example.target\"}")
		ch2 <- toolExecResult{out: out, err: err}
	}()
	var approval2 blackboard.AgentApproval
	waitFor(t, 5*time.Second, "pending second frida_spawn approval", func() bool {
		list, _ := e.board.ListAgentApprovals(solver.ID, 20)
		for _, a := range list {
			if a.Status == "pending" && a.ToolName == "frida_spawn" {
				approval2 = a
				return true
			}
		}
		return false
	})
	if approval2.ID == approval.ID {
		t.Fatalf("expected a new approval for the second call")
	}
	if _, err := e.DecideApproval(approval2.ID, "approve", "tester", "ok"); err != nil {
		t.Fatal(err)
	}
	approved := <-ch2
	if approved.err != nil || approved.out.IsError {
		t.Fatalf("approved frida_spawn: out=%+v err=%v", approved.out, approved.err)
	}
	if extractEvidenceID(approved.out.Output) == "" {
		t.Fatalf("approved frida_spawn must create t evidence:\n%s", approved.out.Output)
	}
	if got := countFridaObservations(t, e, solver.ID, "frida_spawn"); got != beforeT+1 {
		t.Fatalf("approved frida_spawn t observations=%d want %d", got, beforeT+1)
	}
	id := fridaSessionIDFromOutput(t, approved.out.Output)
	read := p3Execute(t, e, solver.ID, "frida_session", fridaJSONSessionID(id))
	if read.IsError || extractEvidenceID(read.Output) == "" {
		t.Fatalf("allowed frida_session read must create t evidence: %+v", read)
	}
	if got := countFridaObservations(t, e, solver.ID, "frida_session"); got != 1 {
		t.Fatalf("frida_session t observations=%d want 1", got)
	}

	// Explicit allow rule for stop, then verify stop evidence and cleanup.
	addAllowRule(t, e, "allow-frida-stop", "frida_stop", "", 100)
	stop := p3Execute(t, e, solver.ID, "frida_stop", fridaJSONSessionID(id))
	if stop.IsError || extractEvidenceID(stop.Output) == "" {
		t.Fatalf("allowed frida_stop should succeed with t evidence: %+v", stop)
	}
	if len(m.sessions) != 0 {
		t.Fatalf("session not cleaned up after stop")
	}

	// Explicit deny rule: denied call runs nothing and creates no evidence.
	addAllowRule(t, e, "allow-all-frida", "frida_*", "", 50)
	if _, err := e.board.UpsertAgentPolicyRule(blackboard.AgentPolicyRule{
		ID: "deny-start", Name: "deny-start", ToolPattern: "frida_start", Priority: 100, Action: "deny", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	beforeRun := runner.runCount()
	denied := p3Execute(t, e, solver.ID, "frida_start", "{\"package_name\":\"com.example.target\"}")
	if denied.Status != "denied" || !strings.Contains(denied.Output, "policy rule deny-start") {
		t.Fatalf("deny rule outcome: %+v", denied)
	}
	if extractEvidenceID(denied.Output) != "" || runner.runCount() != beforeRun {
		t.Fatalf("denied call must not execute or create t evidence")
	}
}

func missingOneFridaSessionID() string {
	return "fs_0123456789abcdef0123456789abcdef"
}

func countFridaObservations(t *testing.T, e *Engine, sessionID, toolName string) int {
	t.Helper()
	return len(fridaObservations(t, e, sessionID, toolName))
}

func fridaObservations(t *testing.T, e *Engine, sessionID, toolName string) []ResearchToolEvidence {
	t.Helper()
	mem, err := NewResearchMemory(e.sessionDir(sessionID))
	if err != nil {
		t.Fatal(err)
	}
	state, err := mem.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	var out []ResearchToolEvidence
	for _, obs := range state.Observations {
		if obs.Tool == toolName {
			out = append(out, obs)
		}
	}
	return out
}
