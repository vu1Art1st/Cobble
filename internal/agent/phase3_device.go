package agent

// Device / Frida / JADX governed adapter (phase 3, ADR-0036). The supported
// subset runs the real CLI tools (adb, frida-ps, jadx) as governed subprocesses
// (sanitized env, timeout, process group, output cap) and reports missing
// dependencies explicitly. Frida session actions (start/spawn/attach/stop/
// session/java_smoke) require the control-plane Frida session manager and are
// reported as unavailable here rather than faked; see the phase-3 status report.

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
	"syscall"
	"time"

	"cobble/internal/blackboard"
)

var (
	deviceSerialRe = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
	packageNameRe  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$`)
	jadxClassRe    = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*(\.[A-Za-z_$][A-Za-z0-9_$]*)+$`)
)

func (b *ToolBroker) deviceCLI(ctx context.Context, call ToolCall, argv []string, timeout time.Duration) (string, int, error) {
	sessionDir := b.sessionDir(call.SessionID)
	workspace := filepath.Join(sessionDir, "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		return "", -1, err
	}
	actx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(actx, argv[0], argv[1:]...)
	cmd.Dir = workspace
	cmd.Env = b.shellEnvFor(call.SessionID, sessionDir)
	outBuf := &limitedBuffer{limit: 256 * 1024}
	errBuf := &limitedBuffer{limit: 32 * 1024}
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	cmd.WaitDelay = 3 * time.Second
	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}
	out := fmt.Sprintf("exit_code: %d\nstdout:\n%s\nstderr:\n%s\n", exitCode, outBuf.String(), errBuf.String())
	if outBuf.truncated {
		out += "stdout_truncated: true\n"
	}
	return out, exitCode, err
}

func (b *ToolBroker) executeDeviceTool(ctx context.Context, call ToolCall, run blackboard.AgentToolRun) (ToolOutcome, error) {
	fail := func(msg string) (ToolOutcome, error) {
		return ToolOutcome{Output: msg, IsError: true, ExitCode: -1}, nil
	}
	var in struct {
		Serial     string `json:"serial"`
		APKPath    string `json:"apk_path"`
		Path       string `json:"path"`
		ClassName  string `json:"class_name"`
		Package    string `json:"package_name"`
		TemplateID string `json:"template_id"`
		Mode       string `json:"mode"`
		SessionID  string `json:"session_id"`
		Spawn      bool   `json:"spawn"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return fail("invalid input: " + err.Error())
	}
	if in.Serial != "" && !deviceSerialRe.MatchString(in.Serial) {
		return fail("invalid serial")
	}
	serialArgs := func() []string {
		if strings.TrimSpace(in.Serial) != "" {
			return []string{"-s", in.Serial}
		}
		return nil
	}
	switch call.ToolName {
	case "device_info":
		adb, err := exec.LookPath("adb")
		if err != nil {
			return fail("device unavailable: adb not found in PATH (install Android platform-tools)")
		}
		argv := append([]string{adb}, serialArgs()...)
		if in.Serial == "" {
			argv = append(argv, "devices", "-l")
		} else {
			argv = append(argv, "shell", "getprop", "ro.product.model")
		}
		out, code, _ := b.deviceCLI(ctx, call, argv, 20*time.Second)
		if code != 0 {
			return ToolOutcome{Output: "device_info failed:\n" + out, IsError: true, ExitCode: code, Status: "failed"}, nil
		}
		if in.Serial != "" {
			extra, _, _ := b.deviceCLI(ctx, call, []string{adb, "-s", in.Serial, "shell", "getprop", "ro.product.cpu.abi"}, 10*time.Second)
			out += "\n" + extra
			ver, _, _ := b.deviceCLI(ctx, call, []string{adb, "-s", in.Serial, "shell", "getprop", "ro.build.version.release"}, 10*time.Second)
			out += "\n" + ver
		}
		return ToolOutcome{Output: truncateText(out, 60000), Status: "completed"}, nil

	case "device_install":
		adb, err := exec.LookPath("adb")
		if err != nil {
			return fail("device unavailable: adb not found in PATH (install Android platform-tools)")
		}
		sessionDir := b.sessionDir(call.SessionID)
		src, err := resolveSessionPath(sessionDir, filepath.Join(sessionDir, "workspace"), in.APKPath, false)
		if err != nil {
			return fail("apk_path: " + err.Error())
		}
		if info, err := os.Stat(src); err != nil || info.IsDir() {
			return fail("apk_path is not a readable file: " + in.APKPath)
		}
		argv := append([]string{adb}, serialArgs()...)
		argv = append(argv, "install", "-r", src)
		out, code, _ := b.deviceCLI(ctx, call, argv, 120*time.Second)
		if code != 0 {
			return ToolOutcome{Output: "device_install failed:\n" + out, IsError: true, ExitCode: code, Status: "failed"}, nil
		}
		return ToolOutcome{Output: truncateText(out, 30000), Status: "completed"}, nil

	case "frida_preflight":
		var sb strings.Builder
		adbPath, adbErr := exec.LookPath("adb")
		fridaPath, fridaErr := exec.LookPath("frida-ps")
		fmt.Fprintf(&sb, "adb: %s\n", dependencyLine(adbPath, adbErr))
		fmt.Fprintf(&sb, "frida-ps: %s\n", dependencyLine(fridaPath, fridaErr))
		if adbErr == nil {
			out, code, _ := b.deviceCLI(ctx, call, []string{adbPath, "devices", "-l"}, 15*time.Second)
			fmt.Fprintf(&sb, "devices (exit %d):\n%s\n", code, out)
		}
		if adbErr == nil && in.Serial != "" {
			out, code, _ := b.deviceCLI(ctx, call, []string{adbPath, "-s", in.Serial, "shell", "ps", "-A"}, 15*time.Second)
			running := strings.Contains(strings.ToLower(out), "frida")
			fmt.Fprintf(&sb, "frida_server_process_observed: %v (exit %d)\n", running, code)
		}
		if adbErr == nil && packageNameRe.MatchString(in.Package) {
			argv := append([]string{adbPath}, serialArgs()...)
			argv = append(argv, "shell", "pm", "list", "packages", in.Package)
			out, code, _ := b.deviceCLI(ctx, call, argv, 15*time.Second)
			fmt.Fprintf(&sb, "package_installed: %v (exit %d)\n", strings.Contains(out, "package:"+in.Package), code)
		}
		blocked := adbErr != nil || fridaErr != nil
		out := sb.String()
		if blocked {
			return ToolOutcome{Output: "dependency missing; frida workflow unavailable:\n" + out, IsError: true, ExitCode: -1, Status: "failed"}, nil
		}
		return ToolOutcome{Output: truncateText(out, 60000), Status: "completed"}, nil

	case "frida_ps":
		frida, err := exec.LookPath("frida-ps")
		if err != nil {
			return fail("frida unavailable: frida-ps not found in PATH (install frida-tools)")
		}
		argv := []string{frida}
		if in.Serial != "" {
			argv = append(argv, "-D", in.Serial)
		} else {
			argv = append(argv, "-U")
		}
		out, code, _ := b.deviceCLI(ctx, call, argv, 30*time.Second)
		if code != 0 {
			return ToolOutcome{Output: "frida_ps failed:\n" + out, IsError: true, ExitCode: code, Status: "failed"}, nil
		}
		return ToolOutcome{Output: truncateText(out, 120000), Status: "completed"}, nil

	case "reverse_jadx_class":
		jadx := strings.TrimSpace(os.Getenv("COBBLE_JADX"))
		if jadx == "" {
			if p, err := exec.LookPath("jadx"); err == nil {
				jadx = p
			}
		}
		if jadx == "" {
			return fail("jadx unavailable: jadx not found in PATH and COBBLE_JADX is unset (install JADX)")
		}
		if !jadxClassRe.MatchString(in.ClassName) {
			return fail("invalid class_name (expected dot-separated class name)")
		}
		sessionDir := b.sessionDir(call.SessionID)
		workspace := filepath.Join(sessionDir, "workspace")
		src, err := resolveSessionPath(sessionDir, workspace, in.Path, false)
		if err != nil {
			return fail("path: " + err.Error())
		}
		if info, err := os.Stat(src); err != nil || info.IsDir() {
			return fail("path is not a readable file: " + in.Path)
		}
		outDir := filepath.Join(workspace, "jadx", newID("j"))
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			return fail("cannot create output dir: " + err.Error())
		}
		argv := []string{jadx, "-d", outDir, "--single-class", in.ClassName, src}
		out, code, _ := b.deviceCLI(ctx, call, argv, 120*time.Second)
		var javaFile string
		_ = filepath.WalkDir(outDir, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if strings.HasSuffix(p, ".java") && strings.Contains(filepath.ToSlash(p), strings.ReplaceAll(in.ClassName, ".", "/")) {
				javaFile = p
				return filepath.SkipAll
			}
			return nil
		})
		if code != 0 || javaFile == "" {
			return ToolOutcome{Output: fmt.Sprintf("jadx could not decompile %s (exit %d):\n%s", in.ClassName, code, truncateText(out, 8000)), IsError: true, ExitCode: code, Status: "failed"}, nil
		}
		data, err := os.ReadFile(javaFile)
		if err != nil {
			return fail("cannot read decompiled source: " + err.Error())
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "class: %s\npath: %s\nbytes: %d\n---\n%s\n", in.ClassName, relToSession(sessionDir, javaFile), len(data), truncateText(string(data), 120000))
		return ToolOutcome{Output: sb.String(), Status: "completed"}, nil

	case "frida_start", "frida_spawn", "frida_spawn_template", "frida_attach", "frida_stop", "frida_session", "frida_java_smoke":
		return ToolOutcome{
			Output:  "frida action " + call.ToolName + " is not available in the phase-3 core adapter: managed Frida sessions still live in the legacy control-plane tool handlers (device/frida contract tests cover them). Supported governed subset: frida_preflight, frida_ps, device_info, device_install, reverse_jadx_class. This gap is recorded in docs/prtseek-replication/status/phase-3.md.",
			IsError: true, ExitCode: -1, Status: "failed",
		}, nil
	}
	return fail("unknown device tool")
}

func dependencyLine(path string, err error) string {
	if err != nil {
		return "missing"
	}
	return path
}
