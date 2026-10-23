package selfheal

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var diffPathPattern = regexp.MustCompile(`(?m)^(?:---|\+\+\+) (?:[ab]/)?([^\t\n]+)`)

func validatePatchPath(path string) error {
	path = filepath.ToSlash(filepath.Clean(path))
	if path == "." || path == "" || strings.HasPrefix(path, "/") || strings.HasPrefix(path, "../") || strings.Contains(path, "/../") {
		return fmt.Errorf("invalid patch path %q", path)
	}
	if path == "tools/manifest.json" || strings.HasPrefix(path, "cmd/cobble/") ||
		strings.HasPrefix(path, "worker/") ||
		(strings.HasPrefix(path, "internal/") &&
			!strings.HasPrefix(path, "internal/grounding/") &&
			!strings.HasPrefix(path, "internal/platform/")) {
		return nil
	}
	return fmt.Errorf("patch path is not allowed: %s", path)
}

func parseDiffPaths(diff string) ([]string, error) {
	matches := diffPathPattern.FindAllStringSubmatch(diff, -1)
	if len(matches) == 0 {
		return nil, fmt.Errorf("unified diff has no +++ file headers")
	}
	seen := make(map[string]bool)
	var paths []string
	for _, match := range matches {
		path := strings.TrimSpace(strings.SplitN(match[1], "\t", 2)[0])
		if path == "/dev/null" {
			return nil, fmt.Errorf("creating or deleting files is not allowed")
		}
		path = filepath.ToSlash(filepath.Clean(path))
		if err := validatePatchPath(path); err != nil {
			return nil, err
		}
		if !seen[path] {
			seen[path] = true
			paths = append(paths, path)
		}
	}
	return paths, nil
}

func (s *Supervisor) applyAndValidate(ctx context.Context, incidentID int64, attempt int, patches []patchFile) (validation, patchPath, backupPath string, err error) {
	if availableMemoryKB() > 0 && availableMemoryKB() < 200*1024 {
		return "skip: available memory below 200MB", "", "", fmt.Errorf("insufficient memory for repair")
	}
	repairDir := filepath.Join(s.cfg.LogDir, "repairs", fmt.Sprintf("%d", incidentID), fmt.Sprintf("attempt-%d", attempt))
	backupDir := filepath.Join(repairDir, "original")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return "", "", "", err
	}
	var combined strings.Builder
	changed := make(map[string]bool)
	for i, patch := range patches {
		paths, err := parseDiffPaths(patch.Diff)
		if err != nil {
			return "", "", "", fmt.Errorf("patch[%d]: %w", i, err)
		}
		found := false
		for _, path := range paths {
			if path == patch.Path {
				found = true
			}
		}
		if !found {
			return "", "", "", fmt.Errorf("patch[%d] declared path %s is absent from diff", i, patch.Path)
		}
		for _, path := range paths {
			full := filepath.Join(s.cfg.Workdir, filepath.FromSlash(path))
			rel, relErr := filepath.Rel(s.cfg.Workdir, full)
			if relErr != nil || strings.HasPrefix(rel, "..") {
				return "", "", "", fmt.Errorf("path escapes workspace: %s", path)
			}
			st, statErr := os.Lstat(full)
			if statErr != nil || !st.Mode().IsRegular() || st.Mode()&os.ModeSymlink != 0 {
				return "", "", "", fmt.Errorf("patch target is not an existing regular file: %s", path)
			}
			if !changed[path] {
				dst := filepath.Join(backupDir, filepath.FromSlash(path))
				if err := copyFile(full, dst, 0o600); err != nil {
					return "", "", "", err
				}
				changed[path] = true
			}
		}
		combined.WriteString(patch.Diff)
		if !strings.HasSuffix(patch.Diff, "\n") {
			combined.WriteByte('\n')
		}
	}
	patchPath = filepath.Join(repairDir, "repair.diff")
	if err := os.WriteFile(patchPath, []byte(combined.String()), 0o600); err != nil {
		return "", patchPath, backupDir, err
	}
	rollback := func() { _ = restoreBackups(s.cfg.Workdir, backupDir) }

	if output, cmdErr := runCommand(ctx, s.cfg.Workdir, "patch", "--batch", "--forward", "--fuzz=0", "--no-backup-if-mismatch", "--reject-file=-", "-p1", "--dry-run", "-i", patchPath); cmdErr != nil {
		rollback()
		return output, patchPath, backupDir, fmt.Errorf("patch dry-run: %w", cmdErr)
	}
	if output, cmdErr := runCommand(ctx, s.cfg.Workdir, "patch", "--batch", "--forward", "--fuzz=0", "--no-backup-if-mismatch", "--reject-file=-", "-p1", "-i", patchPath); cmdErr != nil {
		rollback()
		return output, patchPath, backupDir, fmt.Errorf("apply patch: %w", cmdErr)
	}
	validation, err = s.validateRepair(ctx, changed)
	if err != nil {
		rollback()
		return validation, patchPath, backupDir, err
	}
	return validation, patchPath, backupDir, nil
}

func (s *Supervisor) validateRepair(ctx context.Context, changed map[string]bool) (string, error) {
	var log strings.Builder
	var gofiles []string
	for path := range changed {
		if strings.HasSuffix(path, ".go") {
			gofiles = append(gofiles, path)
		}
	}
	if len(gofiles) > 0 {
		args := append([]string{"-w"}, gofiles...)
		if out, err := runCommand(ctx, s.cfg.Workdir, s.goBin(), args...); err != nil {
			return log.String() + out, fmt.Errorf("gofmt: %w", err)
		}
	}

	if changed["tools/manifest.json"] {
		data, err := os.ReadFile(filepath.Join(s.cfg.Workdir, "tools", "manifest.json"))
		if err != nil || !json.Valid(data) {
			return log.String(), fmt.Errorf("tools/manifest.json is invalid")
		}
	}
	if changedAny(changed, "worker/") {
		out, err := runCommand(ctx, s.cfg.Workdir, s.pythonBin(), "-m", "compileall", "-q", "worker")
		log.WriteString(out)
		if err != nil {
			return log.String(), fmt.Errorf("python compileall: %w", err)
		}
	}

	packages := affectedGoPackages(changed)
	for _, pkg := range packages {
		out, err := runCommand(ctx, s.cfg.Workdir, s.goBin(), "test", "-count=1", pkg)
		log.WriteString(out)
		if err != nil {
			return log.String(), fmt.Errorf("targeted go test %s: %w", pkg, err)
		}
		out, err = runCommand(ctx, s.cfg.Workdir, s.goBin(), "vet", pkg)
		log.WriteString(out)
		if err != nil {
			return log.String(), fmt.Errorf("targeted go vet %s: %w", pkg, err)
		}
	}

	candidate := s.candidatePath()
	if err := os.MkdirAll(filepath.Dir(candidate), 0o755); err != nil {
		return log.String(), err
	}
	promoted := false
	defer func() {
		if !promoted {
			_ = os.Remove(candidate)
		}
	}()
	buildArgs := []string{"build", "-trimpath", "-ldflags=-s -w", "-o", candidate, "./cmd/cobble"}
	out, err := runWithMemoryLimit(ctx, s.cfg.Workdir, s.goBin(), s.cfg.BuildMemoryKB, buildArgs...)
	log.WriteString(out)
	if err != nil {
		return log.String(), fmt.Errorf("candidate build: %w", err)
	}
	out, err = runCommand(ctx, s.cfg.Workdir, s.goBin(), "test", "-count=1", "./...")
	log.WriteString(out)
	if err != nil {
		return log.String(), fmt.Errorf("full go test: %w", err)
	}

	symptomDB := filepath.Join(s.cfg.LogDir, "repairs", ".candidate-smoke.db")
	_ = os.Remove(symptomDB)
	out, err = runCommand(ctx, s.cfg.Workdir, candidate, "-db", symptomDB, "metrics")
	log.WriteString(out)
	_ = os.Remove(symptomDB)
	if err != nil {
		return log.String(), fmt.Errorf("candidate smoke: %w", err)
	}
	if err := promoteBinary(candidate, s.cfg.BinaryPath); err != nil {
		return log.String(), err
	}
	promoted = true
	return log.String(), nil
}

func affectedGoPackages(changed map[string]bool) []string {
	seen := make(map[string]bool)
	var out []string
	for path := range changed {
		if !strings.HasSuffix(path, ".go") {
			continue
		}
		parts := strings.Split(filepath.ToSlash(path), "/")
		var pkg string
		switch {
		case len(parts) >= 2 && parts[0] == "cmd":
			pkg = "./" + strings.Join(parts[:2], "/")
		case len(parts) >= 2 && parts[0] == "internal":
			pkg = "./" + strings.Join(parts[:2], "/")
		default:
			continue
		}
		if !seen[pkg] {
			seen[pkg] = true
			out = append(out, pkg)
		}
	}
	return out
}

func changedAny(changed map[string]bool, prefix string) bool {
	for path := range changed {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func (s *Supervisor) goBin() string {
	if _, err := os.Stat(s.cfg.GoBin); err == nil {
		return s.cfg.GoBin
	}
	if path, err := exec.LookPath("go"); err == nil {
		return path
	}
	return s.cfg.GoBin
}

func (s *Supervisor) pythonBin() string {
	if s.cfg.PythonBin != "" {
		if _, err := os.Stat(s.cfg.PythonBin); err == nil {
			return s.cfg.PythonBin
		}
	}
	if path, err := exec.LookPath("python3"); err == nil {
		return path
	}
	return "python3"
}

func (s *Supervisor) candidatePath() string {
	return filepath.Join(filepath.Dir(s.cfg.BinaryPath), "cobble.candidate")
}

func runCommand(ctx context.Context, dir, name string, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func runWithMemoryLimit(ctx context.Context, dir, goBin string, memoryKB int64, args ...string) (string, error) {
	if memoryKB <= 0 {
		return runCommand(ctx, dir, goBin, args...)
	}
	shArgs := []string{"-c", `ulimit -v "$1"; shift; exec "$@"`, "cobble-build", fmt.Sprintf("%d", memoryKB), goBin}
	shArgs = append(shArgs, args...)
	return runCommand(ctx, dir, "/bin/sh", shArgs...)
}

func copyFile(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func restoreBackups(workdir, backupDir string) error {
	var firstErr error
	_ = filepath.WalkDir(backupDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(backupDir, path)
		if err != nil {
			return nil
		}
		dst := filepath.Join(workdir, rel)
		if err := copyFile(path, dst, 0o644); err != nil && firstErr == nil {
			firstErr = err
		}
		return nil
	})
	return firstErr
}

func promoteBinary(candidate, target string) error {
	if _, err := os.Stat(candidate); err != nil {
		return err
	}
	previous := target + ".previous"
	if _, err := os.Stat(target); err == nil {
		if err := copyFile(target, previous, 0o755); err != nil {
			return err
		}
	}
	tmp := target + ".new"
	if err := copyFile(candidate, tmp, 0o755); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

func availableMemoryKB() int64 {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "MemAvailable:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0
		}
		var kb int64
		_, _ = fmt.Sscan(fields[1], &kb)
		return kb
	}
	return 0
}
