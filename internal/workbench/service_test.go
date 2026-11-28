package workbench

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"cobble/internal/blackboard"
)

func newService(t *testing.T) (*Service, *blackboard.Blackboard) {
	t.Helper()
	board, err := blackboard.Open(filepath.Join(t.TempDir(), "wb.db"))
	if err != nil {
		t.Fatalf("open blackboard: %v", err)
	}
	t.Cleanup(func() { board.Close() })
	return New(board, "epoch-test"), board
}

func projectInput(id string) ProjectInput {
	return ProjectInput{
		ID: id, Name: "Night Shift", Description: "desc", Status: "active",
		Environment: "production", Source: "import", ExternalID: "ext-1",
		SourceID: "bundle-1", ProjectionVersion: "import-v1", Revision: 1,
	}
}

func challengeInput(id, projectID string) ChallengeInput {
	return ChallengeInput{
		ID: id, ProjectID: projectID, Environment: "production", Source: "import",
		Title: "Heap notes", Category: "pwn", Description: "d", Score: 300,
		Status: "active", FlagFormat: "flag{...}", SubmissionPolicyJSON: `{"max_attempts":3}`,
		SourceID: "chal-ext-1", ProjectionVersion: "import-v1", Revision: 1,
		Attachments: []AttachmentInput{{ID: "catt_1", ArtifactID: "art_1", Filename: "notes.txt", Ordinal: 0}},
		CaseIDs:     []string{"case_1"},
	}
}

func TestImportProjectIsIdempotent(t *testing.T) {
	svc, board := newService(t)
	first, created, err := svc.ImportProject(projectInput("prj_a"))
	if err != nil {
		t.Fatalf("first import: %v", err)
	}
	if !created {
		t.Fatal("first import must report created=true")
	}
	second, created, err := svc.ImportProject(projectInput("prj_a"))
	if err != nil {
		t.Fatalf("second import: %v", err)
	}
	if created {
		t.Fatal("re-import must be a no-op")
	}
	if second.ID != first.ID || second.SourceHash != first.SourceHash || second.CreatedAt != first.CreatedAt {
		t.Fatalf("re-import mutated the row: %+v vs %+v", first, second)
	}
	count, err := board.CountProjects("production")
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("want 1 project after double import, got %d", count)
	}
	events, err := board.CountDomainEvents()
	if err != nil {
		t.Fatalf("count events: %v", err)
	}
	if events != 1 {
		t.Fatalf("idempotent re-import must not emit an event, got %d events", events)
	}
}

func TestImportProjectRefusesHashConflict(t *testing.T) {
	svc, board := newService(t)
	if _, _, err := svc.ImportProject(projectInput("prj_a")); err != nil {
		t.Fatalf("seed import: %v", err)
	}
	changed := projectInput("prj_a")
	changed.Name = "Night Shift renamed"
	_, _, err := svc.ImportProject(changed)
	if !errors.Is(err, ErrSourceHashConflict) {
		t.Fatalf("want ErrSourceHashConflict, got %v", err)
	}
	stored, found, err := board.GetProject("prj_a")
	if err != nil || !found {
		t.Fatalf("read back: found=%v err=%v", found, err)
	}
	if stored.Name != "Night Shift" {
		t.Fatalf("conflict must not overwrite the row, got name %q", stored.Name)
	}
}

func TestImportProjectDetectsIdentityConflict(t *testing.T) {
	svc, _ := newService(t)
	if _, _, err := svc.ImportProject(projectInput("prj_a")); err != nil {
		t.Fatalf("seed import: %v", err)
	}
	// Same source identity, different stable id.
	other := projectInput("prj_b")
	if _, _, err := svc.ImportProject(other); !errors.Is(err, ErrIdentityConflict) {
		t.Fatalf("want ErrIdentityConflict, got %v", err)
	}
	// Same id, different source identity.
	third := projectInput("prj_a")
	third.SourceID = "bundle-2"
	if _, _, err := svc.ImportProject(third); !errors.Is(err, ErrIdentityConflict) {
		t.Fatalf("want ErrIdentityConflict for id reuse, got %v", err)
	}
}

func TestImportChallengeRequiresMatchingProject(t *testing.T) {
	svc, _ := newService(t)
	if _, _, err := svc.ImportChallenge(challengeInput("chal_a", "prj_missing")); !errors.Is(err, ErrUnknownProject) {
		t.Fatalf("want ErrUnknownProject, got %v", err)
	}
	if _, _, err := svc.ImportProject(projectInput("prj_a")); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	testEnv := challengeInput("chal_a", "prj_a")
	testEnv.Environment = "test"
	if _, _, err := svc.ImportChallenge(testEnv); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("environment mismatch must be rejected, got %v", err)
	}
}

func TestImportChallengePersistsChildrenAndStaysIdempotent(t *testing.T) {
	svc, board := newService(t)
	if _, _, err := svc.ImportProject(projectInput("prj_a")); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if _, created, err := svc.ImportChallenge(challengeInput("chal_a", "prj_a")); err != nil || !created {
		t.Fatalf("import challenge: created=%v err=%v", created, err)
	}
	if _, created, err := svc.ImportChallenge(challengeInput("chal_a", "prj_a")); err != nil || created {
		t.Fatalf("re-import challenge must be no-op: created=%v err=%v", created, err)
	}
	attachments, err := board.ListWorkbenchChallengeAttachments("chal_a")
	if err != nil {
		t.Fatalf("list attachments: %v", err)
	}
	if len(attachments) != 1 || attachments[0].Filename != "notes.txt" {
		t.Fatalf("attachments not stable across re-import: %+v", attachments)
	}
	scopes, err := board.ListWorkbenchCaseScopes("chal_a")
	if err != nil {
		t.Fatalf("list scopes: %v", err)
	}
	if len(scopes) != 1 || scopes[0].CaseID != "case_1" {
		t.Fatalf("case scope not stable across re-import: %+v", scopes)
	}
	count, err := board.CountWorkbenchChallenges("production")
	if err != nil || count != 1 {
		t.Fatalf("want 1 challenge, got %d err=%v", count, err)
	}
}

func TestImportChallengeRefusesHashConflict(t *testing.T) {
	svc, _ := newService(t)
	if _, _, err := svc.ImportProject(projectInput("prj_a")); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if _, _, err := svc.ImportChallenge(challengeInput("chal_a", "prj_a")); err != nil {
		t.Fatalf("seed challenge: %v", err)
	}
	changed := challengeInput("chal_a", "prj_a")
	changed.Score = 500
	if _, _, err := svc.ImportChallenge(changed); !errors.Is(err, ErrSourceHashConflict) {
		t.Fatalf("want ErrSourceHashConflict, got %v", err)
	}
}

func TestRebuildReplaysIdenticalProjection(t *testing.T) {
	svc, board := newService(t)
	if _, _, err := svc.ImportProject(projectInput("prj_a")); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if _, _, err := svc.ImportChallenge(challengeInput("chal_a", "prj_a")); err != nil {
		t.Fatalf("seed challenge: %v", err)
	}
	before, err := svc.Status("production")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	export, err := svc.Export("production")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	report, err := svc.Rebuild("production", export)
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if report.After["projects"] != before["projects"] || report.After["challenges"] != before["challenges"] ||
		report.After["attachments"] != before["attachments"] || report.After["case_scopes"] != before["case_scopes"] {
		t.Fatalf("rebuild changed counts: before=%v after=%v", before, report.After)
	}
	if report.Created != 2 {
		t.Fatalf("rebuild should recreate 2 rows, got %d", report.Created)
	}
	// Replaying the same export again must not duplicate anything.
	if _, err := svc.Rebuild("production", export); err != nil {
		t.Fatalf("second rebuild: %v", err)
	}
	after, err := svc.Status("production")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if after["challenges"] != before["challenges"] || after["attachments"] != before["attachments"] {
		t.Fatalf("second rebuild duplicated rows: before=%v after=%v", before, after)
	}
	events, err := board.CountDomainEvents()
	if err != nil {
		t.Fatalf("count events: %v", err)
	}
	if events < 4 {
		t.Fatalf("expected create+delete+rebuild events, got %d", events)
	}
}

func TestEnvironmentIsolation(t *testing.T) {
	svc, _ := newService(t)
	if _, _, err := svc.ImportProject(projectInput("prj_a")); err != nil {
		t.Fatalf("seed: %v", err)
	}
	production, err := svc.Status("production")
	if err != nil {
		t.Fatalf("status production: %v", err)
	}
	testEnv, err := svc.Status("test")
	if err != nil {
		t.Fatalf("status test: %v", err)
	}
	if production["projects"] != 1 || testEnv["projects"] != 0 {
		t.Fatalf("environments not isolated: production=%v test=%v", production, testEnv)
	}
}

func TestImportValidation(t *testing.T) {
	svc, _ := newService(t)
	cases := []struct {
		name  string
		input ProjectInput
	}{
		{"bad id prefix", ProjectInput{ID: "chal_x", Name: "n", Environment: "production", Source: "import", SourceID: "s"}},
		{"empty name", ProjectInput{ID: "prj_x", Name: "  ", Environment: "production", Source: "import", SourceID: "s"}},
		{"bad environment", ProjectInput{ID: "prj_x", Name: "n", Environment: "staging", Source: "import", SourceID: "s"}},
		{"bad source", ProjectInput{ID: "prj_x", Name: "n", Environment: "production", Source: "magic", SourceID: "s"}},
		{"bad hash", ProjectInput{ID: "prj_x", Name: "n", Environment: "production", Source: "import", SourceID: "s", SourceHash: "zz"}},
	}
	for _, testCase := range cases {
		if _, _, err := svc.ImportProject(testCase.input); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("%s: want ErrInvalidInput, got %v", testCase.name, err)
		}
	}
}

func TestMigrationIsIdempotentAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reopen.db")
	first, err := blackboard.Open(path)
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	if _, _, err := New(first, "e").ImportProject(projectInput("prj_a")); err != nil {
		t.Fatalf("seed: %v", err)
	}
	first.Close()
	second, err := blackboard.Open(path)
	if err != nil {
		t.Fatalf("reopen must not fail on an already migrated database: %v", err)
	}
	defer second.Close()
	count, err := second.CountProjects("production")
	if err != nil || count != 1 {
		t.Fatalf("row lost across reopen: count=%d err=%v", count, err)
	}
}

func TestApplyMigratesIdempotently(t *testing.T) {
	svc, board := newService(t)
	export := Export{
		Environment: "production",
		Projects: []blackboard.Project{{
			ID: "prj_a", SchemaVersion: "1.0", Name: "Night Shift", Status: "active",
			Environment: "production", Source: "import", SourceID: "bundle-1",
			SourceHash:        "1111111111111111111111111111111111111111111111111111111111111111",
			ProjectionVersion: "import-v1", Revision: 1,
		}},
		Challenges: []blackboard.WorkbenchChallenge{{
			ID: "chal_a", SchemaVersion: "1.0", ProjectID: "prj_a", Environment: "production",
			Source: "import", Title: "Heap notes", Status: "active", SubmissionPolicyJSON: "{}",
			SourceID:          "chal-ext-1",
			SourceHash:        "2222222222222222222222222222222222222222222222222222222222222222",
			ProjectionVersion: "import-v1", Revision: 1,
		}},
		Attachments: map[string][]blackboard.WorkbenchChallengeAttachment{
			"chal_a": {{ID: "catt_1", ChallengeID: "chal_a", ArtifactID: "art_1", Filename: "notes.txt", Ordinal: 0}},
		},
		CaseScopes: map[string][]blackboard.WorkbenchCaseScope{
			"chal_a": {{ChallengeID: "chal_a", CaseID: "case_1", ProjectID: "prj_a", Environment: "production"}},
		},
	}
	first, err := svc.Apply("production", export)
	if err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if first.Created != 2 || first.Replayed != 0 {
		t.Fatalf("first apply should create 2 rows: %+v", first)
	}
	second, err := svc.Apply("production", export)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if second.Created != 0 || second.Replayed != 2 {
		t.Fatalf("second apply must replay only: %+v", second)
	}
	counts, err := board.ProjectionCounts("production")
	if err != nil {
		t.Fatalf("counts: %v", err)
	}
	if counts["projects"] != 1 || counts["challenges"] != 1 || counts["attachments"] != 1 || counts["case_scopes"] != 1 {
		t.Fatalf("apply duplicated rows: %v", counts)
	}
}

func TestCreateProjectMintsIdentity(t *testing.T) {
	svc, board := newService(t)
	project, err := svc.CreateProject(ProjectInput{Name: "Fresh", Environment: "production"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !strings.HasPrefix(project.ID, "prj_") {
		t.Fatalf("id not minted: %q", project.ID)
	}
	if project.Source != "local" || project.SourceID != project.ID {
		t.Fatalf("local defaults wrong: source=%q source_id=%q id=%q", project.Source, project.SourceID, project.ID)
	}
	if project.Revision != 1 || project.Status != "active" {
		t.Fatalf("unexpected initial record: %+v", project)
	}
	if project.SourceHash == "" {
		t.Fatal("create must compute a source hash")
	}
	events, err := board.CountDomainEvents()
	if err != nil || events != 1 {
		t.Fatalf("create must emit exactly one event: events=%d err=%v", events, err)
	}
}

func TestUpdateProjectBumpsRevisionAndKeepsSourceHash(t *testing.T) {
	svc, _ := newService(t)
	created, err := svc.CreateProject(ProjectInput{Name: "Before", Environment: "production"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	name := "After"
	updated, err := svc.UpdateProject(created.ID, ProjectPatch{Name: &name}, created.Revision)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Name != "After" || updated.Revision != created.Revision+1 {
		t.Fatalf("update did not bump revision: %+v", updated)
	}
	if updated.SourceHash != created.SourceHash {
		t.Fatalf("local edit must not rewrite the source hash: %q -> %q", created.SourceHash, updated.SourceHash)
	}
	if _, err := svc.UpdateProject(created.ID, ProjectPatch{Name: &name}, created.Revision); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale revision must conflict, got %v", err)
	}
	empty := "  "
	if _, err := svc.UpdateProject(created.ID, ProjectPatch{Name: &empty}, updated.Revision); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty name must be rejected, got %v", err)
	}
	if _, err := svc.UpdateProject("prj_missing", ProjectPatch{Name: &name}, 1); !errors.Is(err, ErrUnknownProject) {
		t.Fatalf("unknown project must be reported, got %v", err)
	}
}

func TestArchiveProjectRequiresMatchingRevision(t *testing.T) {
	svc, _ := newService(t)
	created, err := svc.CreateProject(ProjectInput{Name: "ToArchive", Environment: "production"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := svc.ArchiveProject(created.ID, created.Revision+5); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("wrong revision must conflict, got %v", err)
	}
	archived, err := svc.ArchiveProject(created.ID, created.Revision)
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if archived.Status != "archived" || archived.Revision != created.Revision+1 {
		t.Fatalf("archive wrong: %+v", archived)
	}
}

func TestChallengeCreateUpdateArchive(t *testing.T) {
	svc, _ := newService(t)
	project, err := svc.CreateProject(ProjectInput{Name: "Host", Environment: "production"})
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	challenge, err := svc.CreateChallenge(ChallengeInput{ProjectID: project.ID, Title: "Notes", Environment: "production"})
	if err != nil {
		t.Fatalf("create challenge: %v", err)
	}
	if !strings.HasPrefix(challenge.ID, "chal_") || challenge.Revision != 1 {
		t.Fatalf("challenge not minted: %+v", challenge)
	}
	score := int64(500)
	status := "solved"
	updated, err := svc.UpdateChallenge(challenge.ID, ChallengePatch{Score: &score, Status: &status}, challenge.Revision)
	if err != nil {
		t.Fatalf("update challenge: %v", err)
	}
	if updated.Score != 500 || updated.Status != "solved" || updated.Revision != 2 {
		t.Fatalf("challenge update wrong: %+v", updated)
	}
	if _, err := svc.UpdateChallenge(challenge.ID, ChallengePatch{Score: &score}, challenge.Revision); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale challenge revision must conflict, got %v", err)
	}
	archived, err := svc.ArchiveChallenge(challenge.ID, updated.Revision)
	if err != nil {
		t.Fatalf("archive challenge: %v", err)
	}
	if archived.Status != "archived" {
		t.Fatalf("challenge not archived: %+v", archived)
	}
	if _, err := svc.ArchiveChallenge("chal_missing", 1); !errors.Is(err, ErrUnknownChallenge) {
		t.Fatalf("unknown challenge must be reported, got %v", err)
	}
}

func TestApplyOperationsRunsOrderedProtocol(t *testing.T) {
	svc, _ := newService(t)
	project := ProjectInput{Name: "Protocol", Environment: "production"}
	results, err := svc.ApplyOperations("production", []Operation{{Op: "project.create", Project: &project}})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(results) != 1 || results[0].ProjectID == "" {
		t.Fatalf("unexpected results: %+v", results)
	}
	projectID := results[0].ProjectID

	// The challenge references the id minted by the previous operation, so it is
	// created in a second call; bundle.import remains the one-shot path.
	challenge := ChallengeInput{Title: "First", Environment: "production", ProjectID: projectID}
	results, err = svc.ApplyOperations("production", []Operation{{Op: "challenge.create", Challenge: &challenge}})
	if err != nil {
		t.Fatalf("apply challenge: %v", err)
	}
	if len(results) != 1 || results[0].ChallengeID == "" {
		t.Fatalf("unexpected challenge result: %+v", results)
	}
	challengeID := results[0].ChallengeID

	name := "Protocol v2"
	score := int64(42)
	followUp := []Operation{
		{Op: "project.update", ID: projectID, ExpectedRevision: 1, ProjectPatch: &ProjectPatch{Name: &name}},
		{Op: "challenge.update", ID: challengeID, ExpectedRevision: 1, ChallengePatch: &ChallengePatch{Score: &score}},
		{Op: "challenge.archive", ID: challengeID, ExpectedRevision: 2},
	}
	results, err = svc.ApplyOperations("production", followUp)
	if err != nil {
		t.Fatalf("apply follow-up: %v", err)
	}
	if results[0].Revision != 2 || results[1].Revision != 2 || results[2].Revision != 3 {
		t.Fatalf("unexpected revisions: %+v", results)
	}
	if _, err := svc.ApplyOperations("production", []Operation{{Op: "project.mystery"}}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("unknown op must be rejected, got %v", err)
	}
	if _, err := svc.ApplyOperations("production", nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty operation list must be rejected, got %v", err)
	}
	// Environment mismatch is refused rather than silently retargeted.
	wrongEnv := ProjectInput{Name: "Elsewhere", Environment: "test"}
	if _, err := svc.ApplyOperations("production", []Operation{{Op: "project.create", Project: &wrongEnv}}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("environment mismatch must be rejected, got %v", err)
	}
}

func TestEventsExposeCoreFactsWithACursor(t *testing.T) {
	svc, _ := newService(t)
	project, err := svc.CreateProject(ProjectInput{Name: "Events", Environment: "production"})
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	challenge, err := svc.CreateChallenge(ChallengeInput{
		ProjectID: project.ID, Title: "Eventful", Environment: "production",
	})
	if err != nil {
		t.Fatalf("challenge: %v", err)
	}
	if _, err := svc.ArchiveChallenge(challenge.ID, challenge.Revision); err != nil {
		t.Fatalf("archive: %v", err)
	}

	views, next, err := svc.Events(0, "production", 100)
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	if len(views) != 3 {
		t.Fatalf("expected 3 events, got %d", len(views))
	}
	wantTypes := []string{EventProjectCreated, EventChallengeCreated, EventChallengeArchived}
	for index, view := range views {
		if view.Type != wantTypes[index] {
			t.Fatalf("event %d type = %q, want %q", index, view.Type, wantTypes[index])
		}
		if view.EventID == "" || view.CreatedAt == "" || !json.Valid(view.Payload) {
			t.Fatalf("event %d is incomplete: %+v", index, view)
		}
		if view.Environment != "production" {
			t.Fatalf("event %d environment = %q", index, view.Environment)
		}
	}
	if next != views[len(views)-1].Seq {
		t.Fatalf("cursor %d did not land on the last event %d", next, views[len(views)-1].Seq)
	}
	var archivePayload map[string]any
	if err := json.Unmarshal(views[2].Payload, &archivePayload); err != nil {
		t.Fatalf("payload: %v", err)
	}
	if archivePayload["status"] != "archived" || archivePayload["challenge_id"] != challenge.ID {
		t.Fatalf("archived payload lost its facts: %v", archivePayload)
	}

	// Reading past the cursor is empty and does not move it.
	empty, sameNext, err := svc.Events(next, "production", 100)
	if err != nil || len(empty) != 0 || sameNext != next {
		t.Fatalf("replay past the cursor: events=%d next=%d err=%v", len(empty), sameNext, err)
	}

	// A reader filtered to another environment sees nothing but still advances.
	other, otherNext, err := svc.Events(0, "test", 100)
	if err != nil || len(other) != 0 || otherNext != next {
		t.Fatalf("environment filter: events=%d next=%d err=%v", len(other), otherNext, err)
	}
}
