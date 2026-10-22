// Package main is the Cobble control-plane entry point.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"cobble/internal/blackboard"
	"cobble/internal/platform"
	"cobble/internal/state"
	"cobble/internal/worker"
)

var version = "0.1.0-m0"

type options struct {
	workerPath  string
	interpreter string
	pollEvery   time.Duration
	workerWait  time.Duration
	memLimitMB  int64
	cpuLimitSec int64
	maxAttempts int
	once        bool
}

func main() {
	// Internal self-shim mode: set rlimits, then exec the real worker command.
	if len(os.Args) > 1 && os.Args[1] == "__shim" {
		if err := worker.Shim(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "shim:", err)
			os.Exit(125)
		}
		return // unreachable after a successful Exec
	}

	fs := flag.NewFlagSet("cobble", flag.ContinueOnError)
	var (
		dbPath      = fs.String("db", "cobble.db", "SQLite database path")
		workerPath  = fs.String("worker", "worker/main.py", "Python worker script")
		interpreter = fs.String("python", "python3", "Python interpreter")
		statePath   = fs.String("state", "state.json", "heartbeat state file path")
		pollEvery   = fs.Duration("poll", 2*time.Second, "pending-intent poll interval")
		wTimeout    = fs.Duration("worker-timeout", 30*time.Second, "per-intent worker timeout")
		memLimitMB  = fs.Int64("mem-limit", 300, "worker RLIMIT_AS in MB")
		cpuSeconds  = fs.Int64("cpu-limit", 60, "worker RLIMIT_CPU in seconds")
		maxAttempts = fs.Int("max-attempts", 3, "attempts before an intent fails permanently")
		once        = fs.Bool("once", false, "process at most one intent, then exit")
	)
	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	bb, err := blackboard.Open(*dbPath)
	if err != nil {
		logger.Error("open blackboard", "err", err)
		os.Exit(1)
	}
	defer bb.Close()

	switch fs.Arg(0) {
	case "add":
		if fs.NArg() != 3 {
			fmt.Fprintln(os.Stderr, "usage: cobble [-flags] add <kind> <payload-json>")
			os.Exit(2)
		}
		kind, payload := fs.Arg(1), fs.Arg(2)
		if !json.Valid([]byte(payload)) {
			fmt.Fprintln(os.Stderr, "payload is not valid JSON")
			os.Exit(2)
		}
		id, err := bb.AddIntent(kind, payload)
		if err != nil {
			logger.Error("add intent", "err", err)
			os.Exit(1)
		}
		fmt.Println(id)

	case "ls":
		intents, err := bb.ListIntents()
		if err != nil {
			logger.Error("list intents", "err", err)
			os.Exit(1)
		}
		enc := json.NewEncoder(os.Stdout)
		for _, it := range intents {
			if err := enc.Encode(it); err != nil {
				logger.Error("encode intent", "err", err)
				os.Exit(1)
			}
		}

	case "":
		opts := options{
			workerPath:  *workerPath,
			interpreter: *interpreter,
			pollEvery:   *pollEvery,
			workerWait:  *wTimeout,
			memLimitMB:  *memLimitMB,
			cpuLimitSec: *cpuSeconds,
			maxAttempts: *maxAttempts,
			once:        *once,
		}
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		hb := state.New(*statePath, version)
		if err := runLoop(ctx, logger, bb, hb, opts); err != nil {
			logger.Error("run loop", "err", err)
			os.Exit(1)
		}

	case "platform-check":
		cfg := platform.Config{
			BaseURL:    os.Getenv("COBBLE_PLATFORM_URL"),
			UID:        os.Getenv("COBBLE_UID"),
			Password:   os.Getenv("COBBLE_PASSWORD"),
			CookiePath: envOr("COBBLE_COOKIE_PATH", "cookies.json"),
			AllowHosts: splitCSV(os.Getenv("COBBLE_ALLOW_HOSTS")),
		}
		pc, err := platform.New(cfg)
		if err != nil {
			logger.Error("platform config", "err", err)
			os.Exit(1)
		}
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		problems, err := pc.ListChallenges(ctx)
		if err != nil {
			logger.Error("platform check failed", "err", err)
			os.Exit(1)
		}
		for _, p := range problems {
			fmt.Printf("%s\t%d\t%s\n", p.PID, p.Score, p.Title)
		}
		logger.Info("platform check ok", "problems", len(problems), "logins", pc.LoginCount())

	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n", fs.Arg(0))
		os.Exit(2)
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func runLoop(ctx context.Context, logger *slog.Logger, bb *blackboard.Blackboard, hb *state.Heartbeat, o options) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := hb.Beat("idle", 0); err != nil {
		logger.Warn("heartbeat write failed", "err", err)
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		it, ok, err := bb.ClaimPending()
		if err != nil {
			logger.Error("claim pending intent", "err", err)
		} else if !ok {
			if err := hb.Beat("idle", 0); err != nil {
				logger.Warn("heartbeat write failed", "err", err)
			}
		} else {
			logger.Info("intent claimed", "id", it.ID, "kind", it.Kind, "attempt", it.Attempts)
			if err := hb.Beat("running", it.ID); err != nil {
				logger.Warn("heartbeat write failed", "err", err)
			}
			handleIntent(ctx, logger, bb, self, it, o)
			if err := hb.Beat("idle", 0); err != nil {
				logger.Warn("heartbeat write failed", "err", err)
			}
			if o.once {
				return nil
			}
			continue // immediately look for the next intent
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(o.pollEvery):
		}
	}
}

func handleIntent(ctx context.Context, logger *slog.Logger, bb *blackboard.Blackboard, self string, it blackboard.Intent, o options) {
	res := worker.Run(ctx, worker.Options{
		Self:        self,
		Script:      o.workerPath,
		Interpreter: o.interpreter,
		MemLimitMB:  o.memLimitMB,
		CPULimitSec: o.cpuLimitSec,
		Timeout:     o.workerWait,
	}, it)

	switch {
	case res.TimedOut:
		msg := "worker timeout after " + o.workerWait.String()
		logger.Warn("worker timed out", "id", it.ID, "attempt", it.Attempts, "stderr_tail", tail(res.Stderr, 400))
		if it.Attempts >= o.maxAttempts {
			if err := bb.FailIntent(it.ID, msg); err != nil {
				logger.Error("fail intent", "id", it.ID, "err", err)
			}
		} else if err := bb.RequeueIntent(it.ID); err != nil {
			logger.Error("requeue intent", "id", it.ID, "err", err)
		}

	case res.Err != nil:
		logger.Error("worker failed", "id", it.ID, "attempt", it.Attempts, "err", res.Err, "stderr_tail", tail(res.Stderr, 400))
		if err := bb.FailIntent(it.ID, res.Err.Error()); err != nil {
			logger.Error("fail intent", "id", it.ID, "err", err)
		}

	default:
		logger.Info("worker ok", "id", it.ID, "kind", it.Kind, "result", string(res.Result))
		if err := bb.FinishIntent(it.ID, string(res.Result)); err != nil {
			logger.Error("finish intent", "id", it.ID, "err", err)
		}
	}
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}
