package state

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"cobble/internal/blackboard"
	"cobble/internal/platform"
)

type recordingSubmitter struct {
	flags []string
}

func (r *recordingSubmitter) SubmitFlag(_ context.Context, _, flag string) (*platform.SubmitResult, error) {
	r.flags = append(r.flags, flag)
	return &platform.SubmitResult{Score: 150}, nil
}

func TestSubmitGroundedUsesGlobalFlagPolicy(t *testing.T) {
	board, err := blackboard.Open(filepath.Join(t.TempDir(), "bb.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { board.Close() })

	const (
		pid      = "6ad85d1aeb498d3d53b0d360"
		password = "dr0pbe4r_BackD00r_pr0tect_by_Te4"
	)
	if err := board.UpsertChallenge(blackboard.Challenge{
		PID: pid, Title: "dropbear", Type: "reverse", Status: "active",
	}); err != nil {
		t.Fatal(err)
	}
	if err := board.AddFact(pid, "decoded universal password: "+password, "tool", 1.0); err != nil {
		t.Fatal(err)
	}
	if err := board.AddFact(pid, "candidate flag: poa::"+password, "model", 0.9); err != nil {
		t.Fatal(err)
	}

	submitter := &recordingSubmitter{}
	machine := &Machine{
		Board:     board,
		Submitter: submitter,
		Cfg: MachineConfig{
			Workdir:          t.TempDir(),
			GlobalFlagFormat: "poa::xxxx",
		},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	details := map[string]*platform.ChallengeDetail{
		pid: {
			PID:              pid,
			Description:      "Recover the universal password. No wrapper is specified.",
			EnableSubmitFlag: true,
		},
	}
	if err := machine.submitGrounded(context.Background(), details); err != nil {
		t.Fatal(err)
	}
	if len(submitter.flags) != 1 || submitter.flags[0] != "poa::"+password {
		t.Fatalf("submitted flags = %v", submitter.flags)
	}
	accepted, err := board.HasAcceptedSubmission(pid)
	if err != nil || !accepted {
		t.Fatalf("accepted = %v, err = %v", accepted, err)
	}
}
