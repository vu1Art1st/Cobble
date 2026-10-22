package worker

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// Shim parses seal flags, applies RLIMIT_AS / RLIMIT_CPU to itself, then
// execs the real worker command in the same process, so the limits also cover
// any subprocesses the worker spawns. Usage:
//
//	cobble __shim --as=<bytes> --cpu=<seconds> -- <command> [args...]
func Shim(args []string) error {
	var as, cpu int64
	var rest []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case strings.HasPrefix(a, "--as="):
			v, err := strconv.ParseInt(a[len("--as="):], 10, 64)
			if err != nil || v <= 0 {
				return fmt.Errorf("shim: bad --as value %q", a)
			}
			as = v
		case strings.HasPrefix(a, "--cpu="):
			v, err := strconv.ParseInt(a[len("--cpu="):], 10, 64)
			if err != nil || v <= 0 {
				return fmt.Errorf("shim: bad --cpu value %q", a)
			}
			cpu = v
		case a == "--":
			rest = args[i+1:]
			i = len(args)
		default:
			return fmt.Errorf("shim: unknown argument %q", a)
		}
	}
	if len(rest) == 0 {
		return fmt.Errorf("shim: missing command after --")
	}

	if as > 0 {
		rl := syscall.Rlimit{Cur: uint64(as), Max: uint64(as)}
		if err := syscall.Setrlimit(syscall.RLIMIT_AS, &rl); err != nil {
			return fmt.Errorf("setrlimit RLIMIT_AS: %w", err)
		}
	}
	if cpu > 0 {
		rl := syscall.Rlimit{Cur: uint64(cpu), Max: uint64(cpu)}
		if err := syscall.Setrlimit(syscall.RLIMIT_CPU, &rl); err != nil {
			return fmt.Errorf("setrlimit RLIMIT_CPU: %w", err)
		}
	}

	// syscall.Exec does not do a PATH lookup; resolve relative names first.
	prog := rest[0]
	if !strings.ContainsRune(prog, '/') {
		resolved, err := exec.LookPath(prog)
		if err != nil {
			return fmt.Errorf("shim: lookup %q: %w", prog, err)
		}
		prog = resolved
	}
	return syscall.Exec(prog, rest, os.Environ())
}
