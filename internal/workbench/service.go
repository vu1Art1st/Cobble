// Package workbench owns the Cobble-core Project/Challenge domain policy:
// idempotent import, source-hash conflict refusal, projection rebuild and
// core-emitted domain events (backend Phase 3A).
//
// Persistence lives in internal/blackboard; this package holds the rules so the
// Python BFF can never be the fact source for these resources.
package workbench

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"cobble/internal/blackboard"
	"cobble/internal/state"
)

// Sentinel policy errors. The BFF maps these onto stable API error codes.
var (
	ErrInvalidInput       = errors.New("workbench: invalid input")
	ErrIdentityConflict   = errors.New("workbench: identity conflict")
	ErrSourceHashConflict = errors.New("workbench: source hash conflict")
	ErrUnknownProject     = errors.New("workbench: unknown project")
	ErrRevisionConflict   = errors.New("workbench: revision conflict")
	ErrUnknownChallenge   = errors.New("workbench: unknown challenge")
)

// Event type vocabulary emitted by Cobble core.
const (
	EventProjectCreated    = "project.created"
	EventProjectUpdated    = "project.updated"
	EventProjectArchived   = "project.archived"
	EventProjectDeleted    = "project.deleted"
	EventChallengeCreated  = "challenge.created"
	EventChallengeUpdated  = "challenge.updated"
	EventChallengeArchived = "challenge.archived"
	EventChallengeDeleted  = "challenge.deleted"
	EventAttachmentsSet    = "challenge.attachments.replaced"
	EventCaseScopeLinked   = "case.scope.linked"
	EventProjectionDelete  = "projection.deleted"
	EventProjectionBuild   = "projection.rebuilt"
)

// Store is the persistence surface this package needs. It is satisfied by
// *blackboard.Blackboard.
type Store interface {
	InsertProject(blackboard.Project) error
	UpdateProject(blackboard.Project) error
	GetProject(id string) (blackboard.Project, bool, error)
	GetProjectBySource(environment, source, sourceID string) (blackboard.Project, bool, error)
	ListProjects(environment string) ([]blackboard.Project, error)
	DeleteProject(id string) error

	InsertWorkbenchChallenge(blackboard.WorkbenchChallenge) error
	UpdateWorkbenchChallenge(blackboard.WorkbenchChallenge) error
	GetWorkbenchChallenge(id string) (blackboard.WorkbenchChallenge, bool, error)
	GetWorkbenchChallengeBySource(environment, source, projectID, sourceID string) (blackboard.WorkbenchChallenge, bool, error)
	ListWorkbenchChallenges(environment, projectID string) ([]blackboard.WorkbenchChallenge, error)
	DeleteWorkbenchChallenge(id string) error

	ReplaceWorkbenchChallengeAttachments(challengeID string, items []blackboard.WorkbenchChallengeAttachment) error
	ListWorkbenchChallengeAttachments(challengeID string) ([]blackboard.WorkbenchChallengeAttachment, error)

	UpsertWorkbenchCaseScope(blackboard.WorkbenchCaseScope) error
	ReopenChallenge(challengeID, reason, source string) (blackboard.ReopenOutcome, error)
	ListWorkbenchCaseScopes(challengeID string) ([]blackboard.WorkbenchCaseScope, error)
	UpsertAsset(challengeID, kind, identityKey, label, payloadJSON string) (blackboard.ChallengeAsset, error)

	ListFlagCandidates(challengeID string, limit int) ([]blackboard.FlagCandidate, error)
	ListFlagDerivationsByCandidate(candidateID int64, limit int) ([]blackboard.FlagDerivation, error)
	GetFlagCandidate(challengeID, flag string) (blackboard.FlagCandidate, bool, error)
	GetFlagCandidateByID(id int64) (blackboard.FlagCandidate, bool, error)
	AddFlagCandidate(blackboard.FlagCandidate) (int64, error)
	SetFlagCandidateStatus(id int64, status string, direct bool) error
	AddFlagDerivation(blackboard.FlagDerivation) (int64, error)
	WasFlagSubmitted(challengeID, flag string) (bool, error)
	AddSubmission(challengeID, flag string) (int64, error)
	UpdateSubmission(id int64, status string, score int) error
	ListSubmissions(challengeID string, limit int) ([]blackboard.Submission, error)

	AppendDomainEvent(blackboard.DomainEvent) (blackboard.DomainEvent, error)
	ListDomainEvents(afterSeq int64, limit int) ([]blackboard.DomainEvent, error)
	ProjectionCounts(environment string) (map[string]int64, error)
	DeleteWorkbenchProjection(environment string) error
}

// Service applies Project/Challenge domain policy on top of a Store.
type Service struct {
	store      Store
	epoch      string
	now        func() string
	submitter  Submitter
	replayMode string
}

// SetFlagReplayMode selects the replay policy the shared grounding decision
// uses. Empty means core's default fallback mode.
func (s *Service) SetFlagReplayMode(mode string) {
	s.replayMode = strings.TrimSpace(mode)
}

// groundingDeps binds the shared verification path to this service's store.
// *blackboard.Blackboard is the only Store implementation, and the verification
// code reads the board directly; this keeps the persistence interface as small
// as the Project/Challenge policy needs it to be.
func (s *Service) groundingDeps() state.GroundingDeps {
	board, _ := s.store.(*blackboard.Blackboard)
	return state.GroundingDeps{Board: board, ReplayMode: s.replayMode}
}

// SetSubmitter installs the platform seam the submission operation uses. A
// nil/absent submitter makes `submission.create` fail closed with
// ErrSubmissionUnavailable rather than reporting an invented verdict.
func (s *Service) SetSubmitter(submitter Submitter) {
	s.submitter = submitter
}

// New builds a Service emitting events stamped with stream epoch.
func New(store Store, streamEpoch string) *Service {
	epoch := strings.TrimSpace(streamEpoch)
	if epoch == "" {
		epoch = "core-workbench-1"
	}
	return &Service{store: store, epoch: epoch, now: blackboard.WorkbenchNow}
}

// ProjectInput is one imported/created project.
type ProjectInput struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Description       string `json:"description"`
	Status            string `json:"status"`
	Environment       string `json:"environment"`
	DefaultModelID    string `json:"default_model_id"`
	DefaultAgentID    string `json:"default_agent_id"`
	DefaultCaseID     string `json:"default_case_id"`
	Source            string `json:"source"`
	ExternalID        string `json:"external_id"`
	SourceID          string `json:"source_id"`
	SourceHash        string `json:"source_hash"`
	ProjectionVersion string `json:"projection_version"`
	Revision          int64  `json:"revision"`
}

// AttachmentInput is one challenge attachment to persist.
type AttachmentInput struct {
	ID         string `json:"id"`
	ArtifactID string `json:"artifact_id"`
	Filename   string `json:"filename"`
	Ordinal    int64  `json:"ordinal"`
}

// ChallengeInput is one imported/created challenge with its attachments and case scopes.
type ChallengeInput struct {
	ID                   string            `json:"id"`
	ProjectID            string            `json:"project_id"`
	Environment          string            `json:"environment"`
	Source               string            `json:"source"`
	ExternalID           string            `json:"external_id"`
	Title                string            `json:"title"`
	Category             string            `json:"category"`
	Description          string            `json:"description"`
	Score                int64             `json:"score"`
	Status               string            `json:"status"`
	FlagFormat           string            `json:"flag_format"`
	SubmissionPolicyJSON string            `json:"submission_policy_json"`
	SourceID             string            `json:"source_id"`
	SourceHash           string            `json:"source_hash"`
	ProjectionVersion    string            `json:"projection_version"`
	Revision             int64             `json:"revision"`
	Attachments          []AttachmentInput `json:"attachments,omitempty"`
	CaseIDs              []string          `json:"case_ids,omitempty"`
}

// BundleInput imports a project together with one challenge.
type BundleInput struct {
	Project   ProjectInput   `json:"project"`
	Challenge ChallengeInput `json:"challenge"`
}

// Export is the full replayable Workbench domain state of one environment.
type Export struct {
	Environment  string                                               `json:"environment"`
	Projects     []blackboard.Project                                 `json:"projects"`
	Challenges   []blackboard.WorkbenchChallenge                      `json:"challenges"`
	Attachments  map[string][]blackboard.WorkbenchChallengeAttachment `json:"attachments"`
	CaseScopes   map[string][]blackboard.WorkbenchCaseScope           `json:"case_scopes"`
	DomainEvents int64                                                `json:"domain_events"`
}

// RebuildReport summarizes a projection delete-and-rebuild cycle.
type RebuildReport struct {
	Environment string           `json:"environment"`
	Before      map[string]int64 `json:"before,omitempty"`
	After       map[string]int64 `json:"after,omitempty"`
	Created     int              `json:"created"`
	Replayed    int              `json:"replayed"`
}

// ImportProject inserts a project once and treats an identical re-import as a no-op.
// A differing hash for the same source identity is refused instead of overwritten.
func (s *Service) ImportProject(in ProjectInput) (blackboard.Project, bool, error) {
	name := strings.TrimSpace(in.Name)
	if strings.TrimSpace(in.ID) == "" {
		minted, err := randomID("prj_")
		if err != nil {
			return blackboard.Project{}, false, err
		}
		in.ID = minted
	}
	if err := validateID("prj_", in.ID); err != nil {
		return blackboard.Project{}, false, err
	}
	if strings.TrimSpace(in.Source) == "" {
		in.Source = "local"
	}
	if name == "" {
		return blackboard.Project{}, false, fmt.Errorf("%w: project name is required", ErrInvalidInput)
	}
	if err := checkLength("project name", name, 160); err != nil {
		return blackboard.Project{}, false, err
	}
	if err := checkLength("project description", in.Description, 8000); err != nil {
		return blackboard.Project{}, false, err
	}
	if err := validateEnvironment(in.Environment); err != nil {
		return blackboard.Project{}, false, err
	}
	if err := validateSource(in.Source); err != nil {
		return blackboard.Project{}, false, err
	}
	if strings.TrimSpace(in.SourceID) == "" {
		// A locally authored project derives its identity from the stable id, as the
		// Phase 2 BFF did; importers still pass an explicit upstream identity.
		if external := strings.TrimSpace(in.ExternalID); external != "" {
			in.SourceID = external
		} else {
			in.SourceID = in.ID
		}
	}
	hash, err := resolveHash(in.SourceHash, projectHashInput{
		Name: name, Description: in.Description, Status: normalizeProjectStatus(in.Status),
		Environment: in.Environment, Source: in.Source, ExternalID: in.ExternalID,
		SourceID: in.SourceID, DefaultModelID: in.DefaultModelID,
		DefaultAgentID: in.DefaultAgentID, DefaultCaseID: in.DefaultCaseID,
	})
	if err != nil {
		return blackboard.Project{}, false, err
	}
	projection := strings.TrimSpace(in.ProjectionVersion)
	if projection == "" {
		projection = "import-v1"
	}
	record := blackboard.Project{
		ID: in.ID, SchemaVersion: "1.0", Name: name, Description: in.Description,
		Status: normalizeProjectStatus(in.Status), Environment: in.Environment,
		DefaultModelID: in.DefaultModelID, DefaultAgentID: in.DefaultAgentID, DefaultCaseID: in.DefaultCaseID,
		Source: in.Source, ExternalID: in.ExternalID, SourceID: in.SourceID,
		SourceHash: hash, ProjectionVersion: projection, Revision: normalizeRevision(in.Revision),
	}

	existing, found, err := s.store.GetProjectBySource(in.Environment, in.Source, in.SourceID)
	if err != nil {
		return blackboard.Project{}, false, err
	}
	if found {
		if existing.ID != record.ID {
			return blackboard.Project{}, false, fmt.Errorf(
				"%w: source identity %s/%s/%s already maps to %s",
				ErrIdentityConflict, in.Environment, in.Source, in.SourceID, existing.ID)
		}
		if existing.SourceHash != hash {
			return blackboard.Project{}, false, fmt.Errorf(
				"%w: project %s already imported with hash %s", ErrSourceHashConflict, existing.ID, existing.SourceHash)
		}
		return existing, false, nil
	}
	if byID, exists, err := s.store.GetProject(record.ID); err != nil {
		return blackboard.Project{}, false, err
	} else if exists {
		return blackboard.Project{}, false, fmt.Errorf(
			"%w: project id %s already exists with source %s/%s/%s",
			ErrIdentityConflict, record.ID, byID.Environment, byID.Source, byID.SourceID)
	}

	now := s.now()
	record.CreatedAt, record.UpdatedAt = now, now
	if err := s.store.InsertProject(record); err != nil {
		return blackboard.Project{}, false, err
	}
	if _, err := s.emit(EventProjectCreated, "project", record.ID, record.ID, record.Environment, map[string]any{
		"project_id": record.ID, "name": record.Name, "source": record.Source,
		"source_hash": record.SourceHash, "environment": record.Environment,
		"status": record.Status, "revision": record.Revision,
	}); err != nil {
		return blackboard.Project{}, false, err
	}
	return record, true, nil
}

// ImportChallenge inserts a challenge once and treats an identical re-import as a no-op.
func (s *Service) ImportChallenge(in ChallengeInput) (blackboard.WorkbenchChallenge, bool, error) {
	if strings.TrimSpace(in.ID) == "" {
		minted, err := randomID("chal_")
		if err != nil {
			return blackboard.WorkbenchChallenge{}, false, err
		}
		in.ID = minted
	}
	if err := validateID("chal_", in.ID); err != nil {
		return blackboard.WorkbenchChallenge{}, false, err
	}
	if err := validateID("prj_", in.ProjectID); err != nil {
		return blackboard.WorkbenchChallenge{}, false, fmt.Errorf("%w: challenge project_id is invalid", ErrInvalidInput)
	}
	if strings.TrimSpace(in.Source) == "" {
		in.Source = "local"
	}
	if strings.TrimSpace(in.Title) == "" {
		return blackboard.WorkbenchChallenge{}, false, fmt.Errorf("%w: challenge title is required", ErrInvalidInput)
	}
	for _, bounded := range []struct {
		field string
		value string
		limit int
	}{
		{"challenge title", in.Title, 200},
		{"challenge category", in.Category, 128},
		{"challenge description", in.Description, 64000},
		{"challenge flag_format", in.FlagFormat, 1000},
	} {
		if err := checkLength(bounded.field, bounded.value, bounded.limit); err != nil {
			return blackboard.WorkbenchChallenge{}, false, err
		}
	}
	if err := validateEnvironment(in.Environment); err != nil {
		return blackboard.WorkbenchChallenge{}, false, err
	}
	if err := validateSource(in.Source); err != nil {
		return blackboard.WorkbenchChallenge{}, false, err
	}
	if strings.TrimSpace(in.SourceID) == "" {
		if external := strings.TrimSpace(in.ExternalID); external != "" {
			in.SourceID = external
		} else {
			in.SourceID = in.ID
		}
	}
	policy := strings.TrimSpace(in.SubmissionPolicyJSON)
	if policy == "" {
		policy = "{}"
	}
	if !json.Valid([]byte(policy)) {
		return blackboard.WorkbenchChallenge{}, false, fmt.Errorf("%w: submission_policy_json is not valid JSON", ErrInvalidInput)
	}
	hash, err := resolveHash(in.SourceHash, challengeHashInput{
		ProjectID: in.ProjectID, Environment: in.Environment, Source: in.Source, ExternalID: in.ExternalID,
		Title: in.Title, Category: in.Category, Description: in.Description, Score: in.Score,
		Status: normalizeChallengeStatus(in.Status), FlagFormat: in.FlagFormat,
		SubmissionPolicyJSON: policy, SourceID: in.SourceID,
	})
	if err != nil {
		return blackboard.WorkbenchChallenge{}, false, err
	}
	projection := strings.TrimSpace(in.ProjectionVersion)
	if projection == "" {
		projection = "import-v1"
	}
	project, found, err := s.store.GetProject(in.ProjectID)
	if err != nil {
		return blackboard.WorkbenchChallenge{}, false, err
	}
	if !found {
		return blackboard.WorkbenchChallenge{}, false, fmt.Errorf("%w: %s", ErrUnknownProject, in.ProjectID)
	}
	if project.Environment != in.Environment {
		return blackboard.WorkbenchChallenge{}, false, fmt.Errorf(
			"%w: challenge environment %s does not match project %s", ErrInvalidInput, in.Environment, project.Environment)
	}
	record := blackboard.WorkbenchChallenge{
		ID: in.ID, SchemaVersion: "1.0", ProjectID: in.ProjectID, Environment: in.Environment,
		Source: in.Source, ExternalID: in.ExternalID, Title: in.Title, Category: in.Category,
		Description: in.Description, Score: in.Score, Status: normalizeChallengeStatus(in.Status),
		FlagFormat: in.FlagFormat, SubmissionPolicyJSON: policy, SourceID: in.SourceID,
		SourceHash: hash, ProjectionVersion: projection, Revision: normalizeRevision(in.Revision),
	}

	existing, found, err := s.store.GetWorkbenchChallengeBySource(in.Environment, in.Source, in.ProjectID, in.SourceID)
	if err != nil {
		return blackboard.WorkbenchChallenge{}, false, err
	}
	created := false
	switch {
	case found && existing.ID != record.ID:
		return blackboard.WorkbenchChallenge{}, false, fmt.Errorf(
			"%w: source identity %s/%s/%s/%s already maps to %s",
			ErrIdentityConflict, in.Environment, in.Source, in.ProjectID, in.SourceID, existing.ID)
	case found && existing.SourceHash != hash:
		return blackboard.WorkbenchChallenge{}, false, fmt.Errorf(
			"%w: challenge %s already imported with hash %s", ErrSourceHashConflict, existing.ID, existing.SourceHash)
	case found:
		record = existing
	default:
		if byID, exists, err := s.store.GetWorkbenchChallenge(record.ID); err != nil {
			return blackboard.WorkbenchChallenge{}, false, err
		} else if exists {
			return blackboard.WorkbenchChallenge{}, false, fmt.Errorf(
				"%w: challenge id %s already exists with source %s/%s/%s",
				ErrIdentityConflict, record.ID, byID.Environment, byID.Source, byID.SourceID)
		}
		now := s.now()
		record.CreatedAt, record.UpdatedAt = now, now
		if err := s.store.InsertWorkbenchChallenge(record); err != nil {
			return blackboard.WorkbenchChallenge{}, false, err
		}
		created = true
	}

	if err := s.applyChallengeChildren(record, in); err != nil {
		return blackboard.WorkbenchChallenge{}, false, err
	}
	if created {
		if _, err := s.emit(EventChallengeCreated, "challenge", record.ID, record.ProjectID, record.Environment, map[string]any{
			"challenge_id": record.ID, "project_id": record.ProjectID, "source": record.Source,
			"source_hash": record.SourceHash, "case_ids": in.CaseIDs,
			"status": record.Status, "revision": record.Revision, "environment": record.Environment,
		}); err != nil {
			return blackboard.WorkbenchChallenge{}, false, err
		}
	}
	return record, created, nil
}

func (s *Service) applyChallengeChildren(record blackboard.WorkbenchChallenge, in ChallengeInput) error {
	if in.Attachments != nil {
		now := s.now()
		items := make([]blackboard.WorkbenchChallengeAttachment, 0, len(in.Attachments))
		for index, attachment := range in.Attachments {
			id := strings.TrimSpace(attachment.ID)
			if id == "" {
				generated, err := randomID("catt_")
				if err != nil {
					return err
				}
				id = generated
			}
			ordinal := attachment.Ordinal
			if ordinal == 0 {
				ordinal = int64(index)
			}
			items = append(items, blackboard.WorkbenchChallengeAttachment{
				ID: id, SchemaVersion: "1.0", ChallengeID: record.ID,
				ArtifactID: attachment.ArtifactID, Filename: attachment.Filename,
				Ordinal: ordinal, CreatedAt: now,
			})
		}
		if err := s.store.ReplaceWorkbenchChallengeAttachments(record.ID, items); err != nil {
			return err
		}
		for _, item := range items {
			payload, err := json.Marshal(map[string]any{
				"artifact_id": item.ArtifactID, "filename": item.Filename, "ordinal": item.Ordinal,
			})
			if err != nil {
				return err
			}
			if _, err := s.store.UpsertAsset(record.ID, "attachment", item.ArtifactID+":"+item.Filename, item.Filename, string(payload)); err != nil {
				return err
			}
		}
	}
	for _, caseID := range in.CaseIDs {
		caseID = strings.TrimSpace(caseID)
		if caseID == "" {
			continue
		}
		now := s.now()
		if err := s.store.UpsertWorkbenchCaseScope(blackboard.WorkbenchCaseScope{
			ChallengeID: record.ID, CaseID: caseID, ProjectID: record.ProjectID,
			Environment: record.Environment, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return err
		}
	}
	return nil
}

// ImportBundle imports a project and its challenge as one replayable unit.
func (s *Service) ImportBundle(in BundleInput) (RebuildReport, error) {
	report := RebuildReport{Environment: in.Project.Environment}
	project, created, err := s.ImportProject(in.Project)
	if err != nil {
		return RebuildReport{}, err
	}
	if created {
		report.Created++
	} else {
		report.Replayed++
	}
	challenge := in.Challenge
	challenge.ProjectID = project.ID
	challenge.Environment = project.Environment
	if _, created, err := s.ImportChallenge(challenge); err != nil {
		return RebuildReport{}, err
	} else if created {
		report.Created++
	} else {
		report.Replayed++
	}
	return report, nil
}

// Export returns the full replayable domain state of one environment.
func (s *Service) Export(environment string) (Export, error) {
	if err := validateEnvironment(environment); err != nil {
		return Export{}, err
	}
	projects, err := s.store.ListProjects(environment)
	if err != nil {
		return Export{}, err
	}
	challenges, err := s.store.ListWorkbenchChallenges(environment, "")
	if err != nil {
		return Export{}, err
	}
	out := Export{
		Environment: environment, Projects: projects, Challenges: challenges,
		Attachments: map[string][]blackboard.WorkbenchChallengeAttachment{},
		CaseScopes:  map[string][]blackboard.WorkbenchCaseScope{},
	}
	for _, challenge := range challenges {
		attachments, err := s.store.ListWorkbenchChallengeAttachments(challenge.ID)
		if err != nil {
			return Export{}, err
		}
		scopes, err := s.store.ListWorkbenchCaseScopes(challenge.ID)
		if err != nil {
			return Export{}, err
		}
		out.Attachments[challenge.ID] = attachments
		out.CaseScopes[challenge.ID] = scopes
	}
	return out, nil
}

// EventView is one core domain event as published to the BFF event stream.
type EventView struct {
	Seq         int64           `json:"seq"`
	EventID     string          `json:"event_id"`
	StreamEpoch string          `json:"stream_epoch"`
	Type        string          `json:"type"`
	ScopeKind   string          `json:"scope_kind"`
	ScopeID     string          `json:"scope_id"`
	ProjectID   string          `json:"project_id"`
	Environment string          `json:"environment"`
	Payload     json.RawMessage `json:"payload"`
	CreatedAt   string          `json:"created_at"`
}

// Events reads the append-only core domain event stream after a cursor. The
// returned cursor is the highest sequence read, so a reader filtered to one
// environment still advances past events belonging to other environments.
func (s *Service) Events(afterSeq int64, environment string, limit int) ([]EventView, int64, error) {
	if environment != "" {
		if err := validateEnvironment(environment); err != nil {
			return nil, afterSeq, err
		}
	}
	records, err := s.store.ListDomainEvents(afterSeq, limit)
	if err != nil {
		return nil, afterSeq, err
	}
	next := afterSeq
	views := make([]EventView, 0, len(records))
	for _, record := range records {
		if record.Seq > next {
			next = record.Seq
		}
		if environment != "" && record.Environment != environment {
			continue
		}
		payload := json.RawMessage(record.Payload)
		if !json.Valid(payload) {
			encoded, err := json.Marshal(record.Payload)
			if err != nil {
				return nil, next, err
			}
			payload = encoded
		}
		views = append(views, EventView{
			Seq: record.Seq, EventID: record.EventID, StreamEpoch: record.StreamEpoch,
			Type: record.Type, ScopeKind: record.ScopeKind, ScopeID: record.ScopeID,
			ProjectID: record.ProjectID, Environment: record.Environment,
			Payload: payload, CreatedAt: record.CreatedAt,
		})
	}
	return views, next, nil
}

// Status reports per-table projection counts for one environment.
func (s *Service) Status(environment string) (map[string]int64, error) {
	if err := validateEnvironment(environment); err != nil {
		return nil, err
	}
	return s.store.ProjectionCounts(environment)
}

// Apply imports an export without deleting anything. This is the idempotent
// migration path: rerunning it over the same export leaves identical rows.
func (s *Service) Apply(environment string, export Export) (RebuildReport, error) {
	if err := validateEnvironment(environment); err != nil {
		return RebuildReport{}, err
	}
	if export.Environment != "" && export.Environment != environment {
		return RebuildReport{}, fmt.Errorf(
			"%w: export environment %s does not match %s", ErrInvalidInput, export.Environment, environment)
	}
	report := RebuildReport{Environment: environment}
	for _, project := range export.Projects {
		input := projectInputFrom(project)
		if _, created, err := s.ImportProject(input); err != nil {
			return RebuildReport{}, err
		} else if created {
			report.Created++
		} else {
			report.Replayed++
		}
	}
	for _, challenge := range export.Challenges {
		input := challengeInputFrom(challenge)
		for _, attachment := range export.Attachments[challenge.ID] {
			input.Attachments = append(input.Attachments, AttachmentInput{
				ID: attachment.ID, ArtifactID: attachment.ArtifactID,
				Filename: attachment.Filename, Ordinal: attachment.Ordinal,
			})
		}
		for _, scope := range export.CaseScopes[challenge.ID] {
			input.CaseIDs = append(input.CaseIDs, scope.CaseID)
		}
		if _, created, err := s.ImportChallenge(input); err != nil {
			return RebuildReport{}, err
		} else if created {
			report.Created++
		} else {
			report.Replayed++
		}
	}
	return report, nil
}

// Rebuild deletes the local projection and replays the given export, proving the
// projection is disposable. It is idempotent: replaying the same export twice
// leaves identical rows.
func (s *Service) Rebuild(environment string, export Export) (RebuildReport, error) {
	if err := validateEnvironment(environment); err != nil {
		return RebuildReport{}, err
	}
	if export.Environment != "" && export.Environment != environment {
		return RebuildReport{}, fmt.Errorf(
			"%w: export environment %s does not match %s", ErrInvalidInput, export.Environment, environment)
	}
	before, err := s.store.ProjectionCounts(environment)
	if err != nil {
		return RebuildReport{}, err
	}
	if err := s.store.DeleteWorkbenchProjection(environment); err != nil {
		return RebuildReport{}, err
	}
	if _, err := s.emit(EventProjectionDelete, "project", "", "", environment, map[string]any{
		"environment": environment, "before": before,
	}); err != nil {
		return RebuildReport{}, err
	}
	report, err := s.Apply(environment, export)
	if err != nil {
		return RebuildReport{}, err
	}
	report.Before = before
	after, err := s.store.ProjectionCounts(environment)
	if err != nil {
		return RebuildReport{}, err
	}
	report.After = after
	if _, err := s.emit(EventProjectionBuild, "project", "", "", environment, map[string]any{
		"environment": environment, "after": after,
	}); err != nil {
		return RebuildReport{}, err
	}
	return report, nil
}

// CreateProject mints a stable id when absent and persists a locally authored project.
func (s *Service) CreateProject(in ProjectInput) (blackboard.Project, error) {
	if strings.TrimSpace(in.Source) == "" {
		in.Source = "local"
	}
	project, _, err := s.ImportProject(in)
	return project, err
}

// ProjectPatch carries the mutable project fields. Identity fields are immutable.
type ProjectPatch struct {
	Name           *string `json:"name,omitempty"`
	Description    *string `json:"description,omitempty"`
	DefaultModelID *string `json:"default_model_id,omitempty"`
	DefaultAgentID *string `json:"default_agent_id,omitempty"`
	DefaultCaseID  *string `json:"default_case_id,omitempty"`
}

// UpdateProject applies a patch under an optimistic revision check. The source
// hash is deliberately preserved: it tracks the imported upstream content, not
// local edits, matching the Phase 2 BFF rules.
func (s *Service) UpdateProject(id string, patch ProjectPatch, expectedRevision int64) (blackboard.Project, error) {
	project, found, err := s.store.GetProject(id)
	if err != nil {
		return blackboard.Project{}, err
	}
	if !found {
		return blackboard.Project{}, fmt.Errorf("%w: %s", ErrUnknownProject, id)
	}
	if err := checkRevision(project.Revision, expectedRevision); err != nil {
		return blackboard.Project{}, err
	}
	if patch.Name != nil {
		name := strings.TrimSpace(*patch.Name)
		if name == "" {
			return blackboard.Project{}, fmt.Errorf("%w: project name must not be empty", ErrInvalidInput)
		}
		if err := checkLength("project name", name, 160); err != nil {
			return blackboard.Project{}, err
		}
		project.Name = name
	}
	if patch.Description != nil {
		if err := checkLength("project description", *patch.Description, 8000); err != nil {
			return blackboard.Project{}, err
		}
		project.Description = *patch.Description
	}
	if patch.DefaultModelID != nil {
		project.DefaultModelID = *patch.DefaultModelID
	}
	if patch.DefaultAgentID != nil {
		project.DefaultAgentID = *patch.DefaultAgentID
	}
	if patch.DefaultCaseID != nil {
		project.DefaultCaseID = *patch.DefaultCaseID
	}
	project.Revision++
	project.UpdatedAt = s.now()
	if err := s.store.UpdateProject(project); err != nil {
		return blackboard.Project{}, err
	}
	if _, err := s.emit(EventProjectUpdated, "project", project.ID, project.ID, project.Environment, map[string]any{
		"project_id": project.ID, "revision": project.Revision,
		"status": project.Status, "environment": project.Environment,
	}); err != nil {
		return blackboard.Project{}, err
	}
	return project, nil
}

// ArchiveProject marks a project archived under an optimistic revision check.
func (s *Service) ArchiveProject(id string, expectedRevision int64) (blackboard.Project, error) {
	project, found, err := s.store.GetProject(id)
	if err != nil {
		return blackboard.Project{}, err
	}
	if !found {
		return blackboard.Project{}, fmt.Errorf("%w: %s", ErrUnknownProject, id)
	}
	if err := checkRevision(project.Revision, expectedRevision); err != nil {
		return blackboard.Project{}, err
	}
	if project.Status == "archived" {
		return project, nil
	}
	project.Status = "archived"
	project.Revision++
	project.UpdatedAt = s.now()
	if err := s.store.UpdateProject(project); err != nil {
		return blackboard.Project{}, err
	}
	if _, err := s.emit(EventProjectArchived, "project", project.ID, project.ID, project.Environment, map[string]any{
		"project_id": project.ID, "revision": project.Revision,
		"status": project.Status, "environment": project.Environment,
	}); err != nil {
		return blackboard.Project{}, err
	}
	return project, nil
}

// CreateChallenge mints a stable id when absent and persists a locally authored challenge.
func (s *Service) CreateChallenge(in ChallengeInput) (blackboard.WorkbenchChallenge, error) {
	if strings.TrimSpace(in.Source) == "" {
		in.Source = "local"
	}
	challenge, _, err := s.ImportChallenge(in)
	return challenge, err
}

// ChallengePatch carries the mutable challenge fields.
type ChallengePatch struct {
	Title                *string `json:"title,omitempty"`
	Category             *string `json:"category,omitempty"`
	Description          *string `json:"description,omitempty"`
	Score                *int64  `json:"score,omitempty"`
	Status               *string `json:"status,omitempty"`
	FlagFormat           *string `json:"flag_format,omitempty"`
	SubmissionPolicyJSON *string `json:"submission_policy_json,omitempty"`
}

// UpdateChallenge applies a patch under an optimistic revision check.
func (s *Service) UpdateChallenge(id string, patch ChallengePatch, expectedRevision int64) (blackboard.WorkbenchChallenge, error) {
	challenge, found, err := s.store.GetWorkbenchChallenge(id)
	if err != nil {
		return blackboard.WorkbenchChallenge{}, err
	}
	if !found {
		return blackboard.WorkbenchChallenge{}, fmt.Errorf("%w: %s", ErrUnknownChallenge, id)
	}
	if err := checkRevision(challenge.Revision, expectedRevision); err != nil {
		return blackboard.WorkbenchChallenge{}, err
	}
	if patch.Title != nil {
		title := strings.TrimSpace(*patch.Title)
		if title == "" {
			return blackboard.WorkbenchChallenge{}, fmt.Errorf("%w: challenge title must not be empty", ErrInvalidInput)
		}
		if err := checkLength("challenge title", title, 200); err != nil {
			return blackboard.WorkbenchChallenge{}, err
		}
		challenge.Title = title
	}
	if patch.Category != nil {
		challenge.Category = *patch.Category
	}
	if patch.Description != nil {
		challenge.Description = *patch.Description
	}
	if patch.Score != nil {
		if *patch.Score < 0 {
			return blackboard.WorkbenchChallenge{}, fmt.Errorf("%w: challenge score must not be negative", ErrInvalidInput)
		}
		challenge.Score = *patch.Score
	}
	if patch.Status != nil {
		challenge.Status = normalizeChallengeStatus(*patch.Status)
	}
	if patch.FlagFormat != nil {
		challenge.FlagFormat = *patch.FlagFormat
	}
	if patch.SubmissionPolicyJSON != nil {
		policy := strings.TrimSpace(*patch.SubmissionPolicyJSON)
		if policy == "" {
			policy = "{}"
		}
		if !json.Valid([]byte(policy)) {
			return blackboard.WorkbenchChallenge{}, fmt.Errorf("%w: submission_policy_json is not valid JSON", ErrInvalidInput)
		}
		challenge.SubmissionPolicyJSON = policy
	}
	challenge.Revision++
	challenge.UpdatedAt = s.now()
	if err := s.store.UpdateWorkbenchChallenge(challenge); err != nil {
		return blackboard.WorkbenchChallenge{}, err
	}
	if _, err := s.emit(EventChallengeUpdated, "challenge", challenge.ID, challenge.ProjectID, challenge.Environment, map[string]any{
		"challenge_id": challenge.ID, "project_id": challenge.ProjectID,
		"status": challenge.Status, "revision": challenge.Revision,
		"environment": challenge.Environment,
	}); err != nil {
		return blackboard.WorkbenchChallenge{}, err
	}
	return challenge, nil
}

// ArchiveChallenge marks a challenge archived under an optimistic revision check.
func (s *Service) ArchiveChallenge(id string, expectedRevision int64) (blackboard.WorkbenchChallenge, error) {
	challenge, found, err := s.store.GetWorkbenchChallenge(id)
	if err != nil {
		return blackboard.WorkbenchChallenge{}, err
	}
	if !found {
		return blackboard.WorkbenchChallenge{}, fmt.Errorf("%w: %s", ErrUnknownChallenge, id)
	}
	if err := checkRevision(challenge.Revision, expectedRevision); err != nil {
		return blackboard.WorkbenchChallenge{}, err
	}
	if challenge.Status == "archived" {
		return challenge, nil
	}
	challenge.Status = "archived"
	challenge.Revision++
	challenge.UpdatedAt = s.now()
	if err := s.store.UpdateWorkbenchChallenge(challenge); err != nil {
		return blackboard.WorkbenchChallenge{}, err
	}
	if _, err := s.emit(EventChallengeArchived, "challenge", challenge.ID, challenge.ProjectID, challenge.Environment, map[string]any{
		"challenge_id": challenge.ID, "project_id": challenge.ProjectID,
		"status": challenge.Status, "revision": challenge.Revision,
		"environment": challenge.Environment,
	}); err != nil {
		return blackboard.WorkbenchChallenge{}, err
	}
	return challenge, nil
}

// ReopenChallenge reopens a solved challenge through the explicit feedback path.
// It never edits old candidates, submissions or facts.
func (s *Service) ReopenChallenge(id string, expectedRevision int64, reason, source string) (blackboard.WorkbenchChallenge, blackboard.ReopenOutcome, error) {
	challenge, found, err := s.store.GetWorkbenchChallenge(id)
	if err != nil {
		return blackboard.WorkbenchChallenge{}, blackboard.ReopenOutcome{}, err
	}
	if !found {
		return blackboard.WorkbenchChallenge{}, blackboard.ReopenOutcome{}, fmt.Errorf("%w: %s", ErrUnknownChallenge, id)
	}
	if err := checkRevision(challenge.Revision, expectedRevision); err != nil {
		return blackboard.WorkbenchChallenge{}, blackboard.ReopenOutcome{}, err
	}
	outcome, err := s.store.ReopenChallenge(id, reason, source)
	if err != nil {
		return blackboard.WorkbenchChallenge{}, blackboard.ReopenOutcome{}, err
	}
	updated, found, err := s.store.GetWorkbenchChallenge(id)
	if err != nil {
		return blackboard.WorkbenchChallenge{}, blackboard.ReopenOutcome{}, err
	}
	if !found {
		return blackboard.WorkbenchChallenge{}, blackboard.ReopenOutcome{}, fmt.Errorf("%w: %s", ErrUnknownChallenge, id)
	}
	if _, err := s.emit(EventChallengeUpdated, "challenge", updated.ID, updated.ProjectID, updated.Environment, map[string]any{
		"challenge_id": updated.ID, "project_id": updated.ProjectID,
		"status": updated.Status, "revision": updated.Revision,
		"environment": updated.Environment, "reopened": outcome.Reopened,
		"feedback_fact_id":     outcome.FeedbackFactID,
		"feedback_fact_source": outcome.FeedbackFactSource,
		"reason":               reason, "source": source,
	}); err != nil {
		return blackboard.WorkbenchChallenge{}, blackboard.ReopenOutcome{}, err
	}
	return updated, outcome, nil
}

// Operation is one command in the core write protocol the BFF drives.
type Operation struct {
	Op               string          `json:"op"`
	Project          *ProjectInput   `json:"project,omitempty"`
	Challenge        *ChallengeInput `json:"challenge,omitempty"`
	Bundle           *BundleInput    `json:"bundle,omitempty"`
	ID               string          `json:"id,omitempty"`
	ExpectedRevision int64           `json:"expected_revision,omitempty"`
	ProjectPatch     *ProjectPatch   `json:"project_patch,omitempty"`
	ChallengePatch   *ChallengePatch `json:"challenge_patch,omitempty"`

	// Flag-write operands (candidate.create / candidate.ground /
	// candidate.reject / submission.create).
	ChallengeID    string `json:"challenge_id,omitempty"`
	CandidateID    int64  `json:"candidate_id,omitempty"`
	SourceFactID   int64  `json:"source_fact_id,omitempty"`
	Flag           string `json:"flag,omitempty"`
	Body           string `json:"body,omitempty"`
	Reason         string `json:"reason,omitempty"`
	FeedbackSource string `json:"feedback_source,omitempty"`
}

// OperationResult reports the outcome of one operation. The authoritative record
// is echoed so callers can refresh a read projection without a second round trip.
type OperationResult struct {
	Op          string                         `json:"op"`
	ProjectID   string                         `json:"project_id,omitempty"`
	ChallengeID string                         `json:"challenge_id,omitempty"`
	Revision    int64                          `json:"revision,omitempty"`
	Created     bool                           `json:"created,omitempty"`
	Project     *blackboard.Project            `json:"project,omitempty"`
	Challenge   *blackboard.WorkbenchChallenge `json:"challenge,omitempty"`
	CandidateID int64                          `json:"candidate_id,omitempty"`
	Grounded    bool                           `json:"grounded,omitempty"`
	Candidate   *Candidate                     `json:"candidate,omitempty"`
	Submission  *blackboard.Submission         `json:"submission,omitempty"`
	Reopen      *blackboard.ReopenOutcome      `json:"reopen,omitempty"`
}

// ApplyOperations runs the ordered write protocol. Operations apply in order and
// fail fast; each one is individually durable, so a failure reports the failing
// index while every earlier operation stays committed.
func (s *Service) ApplyOperations(environment string, operations []Operation) ([]OperationResult, error) {
	if err := validateEnvironment(environment); err != nil {
		return nil, err
	}
	if len(operations) == 0 {
		return nil, fmt.Errorf("%w: at least one operation is required", ErrInvalidInput)
	}
	results := make([]OperationResult, 0, len(operations))
	for index, operation := range operations {
		result, err := s.applyOperation(environment, operation)
		if err != nil {
			return results, fmt.Errorf("operation %d (%s): %w", index, operation.Op, err)
		}
		results = append(results, result)
	}
	return results, nil
}

func (s *Service) applyOperation(environment string, operation Operation) (OperationResult, error) {
	switch operation.Op {
	case "project.create":
		if operation.Project == nil {
			return OperationResult{}, fmt.Errorf("%w: project.create needs a project", ErrInvalidInput)
		}
		input := *operation.Project
		if err := inheritEnvironment(&input.Environment, environment); err != nil {
			return OperationResult{}, err
		}
		project, err := s.CreateProject(input)
		if err != nil {
			return OperationResult{}, err
		}
		return OperationResult{
			Op: operation.Op, ProjectID: project.ID, Revision: project.Revision,
			Created: true, Project: &project,
		}, nil

	case "project.update":
		if operation.ProjectPatch == nil {
			return OperationResult{}, fmt.Errorf("%w: project.update needs a project_patch", ErrInvalidInput)
		}
		project, err := s.UpdateProject(operation.ID, *operation.ProjectPatch, operation.ExpectedRevision)
		if err != nil {
			return OperationResult{}, err
		}
		return OperationResult{Op: operation.Op, ProjectID: project.ID, Revision: project.Revision, Project: &project}, nil

	case "project.archive":
		project, err := s.ArchiveProject(operation.ID, operation.ExpectedRevision)
		if err != nil {
			return OperationResult{}, err
		}
		return OperationResult{Op: operation.Op, ProjectID: project.ID, Revision: project.Revision, Project: &project}, nil

	case "challenge.create":
		if operation.Challenge == nil {
			return OperationResult{}, fmt.Errorf("%w: challenge.create needs a challenge", ErrInvalidInput)
		}
		input := *operation.Challenge
		if err := inheritEnvironment(&input.Environment, environment); err != nil {
			return OperationResult{}, err
		}
		challenge, err := s.CreateChallenge(input)
		if err != nil {
			return OperationResult{}, err
		}
		return OperationResult{
			Op: operation.Op, ChallengeID: challenge.ID, ProjectID: challenge.ProjectID,
			Revision: challenge.Revision, Created: true, Challenge: &challenge,
		}, nil

	case "challenge.update":
		if operation.ChallengePatch == nil {
			return OperationResult{}, fmt.Errorf("%w: challenge.update needs a challenge_patch", ErrInvalidInput)
		}
		challenge, err := s.UpdateChallenge(operation.ID, *operation.ChallengePatch, operation.ExpectedRevision)
		if err != nil {
			return OperationResult{}, err
		}
		return OperationResult{
			Op: operation.Op, ChallengeID: challenge.ID, ProjectID: challenge.ProjectID,
			Revision: challenge.Revision, Challenge: &challenge,
		}, nil

	case "challenge.archive":
		challenge, err := s.ArchiveChallenge(operation.ID, operation.ExpectedRevision)
		if err != nil {
			return OperationResult{}, err
		}
		return OperationResult{
			Op: operation.Op, ChallengeID: challenge.ID, ProjectID: challenge.ProjectID,
			Revision: challenge.Revision, Challenge: &challenge,
		}, nil

	case "challenge.reopen":
		challenge, outcome, err := s.ReopenChallenge(operation.ID, operation.ExpectedRevision, operation.Reason, operation.FeedbackSource)
		if err != nil {
			return OperationResult{}, err
		}
		return OperationResult{
			Op: operation.Op, ChallengeID: challenge.ID, ProjectID: challenge.ProjectID,
			Revision: challenge.Revision, Challenge: &challenge, Reopen: &outcome,
		}, nil

	case "bundle.import":
		if operation.Bundle == nil {
			return OperationResult{}, fmt.Errorf("%w: bundle.import needs a bundle", ErrInvalidInput)
		}
		bundle := *operation.Bundle
		if err := inheritEnvironment(&bundle.Project.Environment, environment); err != nil {
			return OperationResult{}, err
		}
		if err := inheritEnvironment(&bundle.Challenge.Environment, environment); err != nil {
			return OperationResult{}, err
		}
		report, err := s.ImportBundle(bundle)
		if err != nil {
			return OperationResult{}, err
		}
		return OperationResult{Op: operation.Op, Created: report.Created > 0}, nil

	case "candidate.create":
		candidate, created, err := s.CreateCandidate(operation.ChallengeID, operation.SourceFactID, operation.Flag, operation.Body)
		if err != nil {
			return OperationResult{}, err
		}
		return OperationResult{
			Op: operation.Op, ChallengeID: candidate.ChallengeID,
			CandidateID: candidate.ID, Created: created, Candidate: &candidate,
		}, nil

	case "candidate.ground":
		candidate, err := s.GetCandidate(operation.ChallengeID, operation.CandidateID)
		if err != nil {
			return OperationResult{}, err
		}
		verdict, err := s.groundingDeps().GroundStoredCandidate(context.Background(), operation.ChallengeID, candidate.ID)
		if err != nil {
			return OperationResult{}, err
		}
		grounded, err := s.RecordGrounding(operation.ChallengeID, candidate.ID, verdict)
		if err != nil {
			return OperationResult{}, err
		}
		return OperationResult{
			Op: operation.Op, ChallengeID: grounded.ChallengeID,
			CandidateID: grounded.ID, Grounded: verdict.Grounded, Candidate: &grounded,
		}, nil

	case "candidate.reject":
		candidate, err := s.RejectCandidate(operation.ChallengeID, operation.CandidateID, operation.Reason)
		if err != nil {
			return OperationResult{}, err
		}
		return OperationResult{
			Op: operation.Op, ChallengeID: candidate.ChallengeID,
			CandidateID: candidate.ID, Candidate: &candidate,
		}, nil

	case "submission.create":
		submission, err := s.CreateSubmission(context.Background(), operation.ChallengeID, operation.CandidateID, operation.Flag, s.submitter)
		if err != nil {
			return OperationResult{}, err
		}
		return OperationResult{
			Op: operation.Op, ChallengeID: submission.ChallengeID,
			CandidateID: operation.CandidateID, Submission: &submission,
		}, nil
	}
	return OperationResult{}, fmt.Errorf("%w: unknown operation %q", ErrInvalidInput, operation.Op)
}

func inheritEnvironment(target *string, environment string) error {
	value := strings.TrimSpace(*target)
	switch {
	case value == "":
		*target = environment
		return nil
	case value != environment:
		return fmt.Errorf("%w: operation environment %s does not match %s", ErrInvalidInput, value, environment)
	}
	return nil
}

func checkRevision(current, expected int64) error {
	if expected <= 0 || current == expected {
		return nil
	}
	return fmt.Errorf("%w: expected revision %d but the record is at %d", ErrRevisionConflict, expected, current)
}

func (s *Service) emit(eventType, scopeKind, scopeID, projectID, environment string, payload map[string]any) (blackboard.DomainEvent, error) {
	eventID, err := randomID("evt_")
	if err != nil {
		return blackboard.DomainEvent{}, err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return blackboard.DomainEvent{}, err
	}
	return s.store.AppendDomainEvent(blackboard.DomainEvent{
		EventID: eventID, StreamEpoch: s.epoch, Type: eventType, ScopeKind: scopeKind,
		ScopeID: scopeID, ProjectID: projectID, Environment: environment,
		Payload: string(body), CreatedAt: s.now(),
	})
}

type projectHashInput struct {
	Name           string `json:"name"`
	Description    string `json:"description"`
	Status         string `json:"status"`
	Environment    string `json:"environment"`
	Source         string `json:"source"`
	ExternalID     string `json:"external_id"`
	SourceID       string `json:"source_id"`
	DefaultModelID string `json:"default_model_id"`
	DefaultAgentID string `json:"default_agent_id"`
	DefaultCaseID  string `json:"default_case_id"`
}

type challengeHashInput struct {
	ProjectID            string `json:"project_id"`
	Environment          string `json:"environment"`
	Source               string `json:"source"`
	ExternalID           string `json:"external_id"`
	Title                string `json:"title"`
	Category             string `json:"category"`
	Description          string `json:"description"`
	Score                int64  `json:"score"`
	Status               string `json:"status"`
	FlagFormat           string `json:"flag_format"`
	SubmissionPolicyJSON string `json:"submission_policy_json"`
	SourceID             string `json:"source_id"`
}

type hashable interface {
	projectHashInput | challengeHashInput
}

// CanonicalHash hashes the identity-bearing fields of an import payload.
func CanonicalHash[T hashable](value T) (string, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

func resolveHash[T hashable](provided string, value T) (string, error) {
	provided = strings.ToLower(strings.TrimSpace(provided))
	if provided == "" {
		return CanonicalHash(value)
	}
	if len(provided) != 64 || strings.Trim(provided, "0123456789abcdef") != "" {
		return "", fmt.Errorf("%w: source_hash must be 64 lowercase hex characters", ErrInvalidInput)
	}
	return provided, nil
}

func projectInputFrom(p blackboard.Project) ProjectInput {
	return ProjectInput{
		ID: p.ID, Name: p.Name, Description: p.Description, Status: p.Status,
		Environment: p.Environment, DefaultModelID: p.DefaultModelID,
		DefaultAgentID: p.DefaultAgentID, DefaultCaseID: p.DefaultCaseID,
		Source: p.Source, ExternalID: p.ExternalID, SourceID: p.SourceID,
		SourceHash: p.SourceHash, ProjectionVersion: p.ProjectionVersion, Revision: p.Revision,
	}
}

func challengeInputFrom(c blackboard.WorkbenchChallenge) ChallengeInput {
	return ChallengeInput{
		ID: c.ID, ProjectID: c.ProjectID, Environment: c.Environment, Source: c.Source,
		ExternalID: c.ExternalID, Title: c.Title, Category: c.Category, Description: c.Description,
		Score: c.Score, Status: c.Status, FlagFormat: c.FlagFormat,
		SubmissionPolicyJSON: c.SubmissionPolicyJSON, SourceID: c.SourceID,
		SourceHash: c.SourceHash, ProjectionVersion: c.ProjectionVersion, Revision: c.Revision,
	}
}

func validateID(prefix, value string) error {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, prefix) || len(value) <= len(prefix) {
		return fmt.Errorf("%w: id %q must start with %q", ErrInvalidInput, value, prefix)
	}
	return nil
}

func validateEnvironment(value string) error {
	if value != "production" && value != "test" {
		return fmt.Errorf("%w: environment %q must be production or test", ErrInvalidInput, value)
	}
	return nil
}

// checkLength keeps core inside the bounds the BFF projection declares, so a
// core-accepted record can always be represented there.
func checkLength(field, value string, limit int) error {
	if utf8.RuneCountInString(value) > limit {
		return fmt.Errorf("%w: %s must be at most %d characters", ErrInvalidInput, field, limit)
	}
	return nil
}

func validateSource(value string) error {
	switch value {
	case "platform", "local", "import", "legacy_case_projection":
		return nil
	}
	return fmt.Errorf("%w: source %q is not supported", ErrInvalidInput, value)
}

func normalizeProjectStatus(value string) string {
	if strings.TrimSpace(value) == "archived" {
		return "archived"
	}
	return "active"
}

func normalizeChallengeStatus(value string) string {
	switch strings.TrimSpace(value) {
	case "active", "solved", "failed", "archived", "unseen":
		return strings.TrimSpace(value)
	}
	return "unseen"
}

func normalizeRevision(value int64) int64 {
	if value < 1 {
		return 1
	}
	return value
}

func randomID(prefix string) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(buf), nil
}
