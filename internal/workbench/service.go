// Package workbench owns the Cobble-core Project/Challenge domain policy:
// idempotent import, source-hash conflict refusal, projection rebuild and
// core-emitted domain events (backend Phase 3A).
//
// Persistence lives in internal/blackboard; this package holds the rules so the
// Python BFF can never be the fact source for these resources.
package workbench

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"cobble/internal/blackboard"
)

// Sentinel policy errors. The BFF maps these onto stable API error codes.
var (
	ErrInvalidInput       = errors.New("workbench: invalid input")
	ErrIdentityConflict   = errors.New("workbench: identity conflict")
	ErrSourceHashConflict = errors.New("workbench: source hash conflict")
	ErrUnknownProject     = errors.New("workbench: unknown project")
)

// Event type vocabulary emitted by Cobble core.
const (
	EventProjectCreated   = "project.created"
	EventProjectUpdated   = "project.updated"
	EventProjectArchived  = "project.archived"
	EventProjectDeleted   = "project.deleted"
	EventChallengeCreated = "challenge.created"
	EventChallengeUpdated = "challenge.updated"
	EventChallengeDeleted = "challenge.deleted"
	EventAttachmentsSet   = "challenge.attachments.replaced"
	EventCaseScopeLinked  = "case.scope.linked"
	EventProjectionDelete = "projection.deleted"
	EventProjectionBuild  = "projection.rebuilt"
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
	ListWorkbenchCaseScopes(challengeID string) ([]blackboard.WorkbenchCaseScope, error)

	AppendDomainEvent(blackboard.DomainEvent) (blackboard.DomainEvent, error)
	ProjectionCounts(environment string) (map[string]int64, error)
	DeleteWorkbenchProjection(environment string) error
}

// Service applies Project/Challenge domain policy on top of a Store.
type Service struct {
	store Store
	epoch string
	now   func() string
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
	if err := validateID("prj_", in.ID); err != nil {
		return blackboard.Project{}, false, err
	}
	if name == "" {
		return blackboard.Project{}, false, fmt.Errorf("%w: project name is required", ErrInvalidInput)
	}
	if err := validateEnvironment(in.Environment); err != nil {
		return blackboard.Project{}, false, err
	}
	if err := validateSource(in.Source); err != nil {
		return blackboard.Project{}, false, err
	}
	if strings.TrimSpace(in.SourceID) == "" {
		return blackboard.Project{}, false, fmt.Errorf("%w: project source_id is required", ErrInvalidInput)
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
		"project_id": record.ID, "name": record.Name, "source": record.Source, "source_hash": record.SourceHash,
	}); err != nil {
		return blackboard.Project{}, false, err
	}
	return record, true, nil
}

// ImportChallenge inserts a challenge once and treats an identical re-import as a no-op.
func (s *Service) ImportChallenge(in ChallengeInput) (blackboard.WorkbenchChallenge, bool, error) {
	if err := validateID("chal_", in.ID); err != nil {
		return blackboard.WorkbenchChallenge{}, false, err
	}
	if err := validateID("prj_", in.ProjectID); err != nil {
		return blackboard.WorkbenchChallenge{}, false, fmt.Errorf("%w: challenge project_id is invalid", ErrInvalidInput)
	}
	if strings.TrimSpace(in.Title) == "" {
		return blackboard.WorkbenchChallenge{}, false, fmt.Errorf("%w: challenge title is required", ErrInvalidInput)
	}
	if err := validateEnvironment(in.Environment); err != nil {
		return blackboard.WorkbenchChallenge{}, false, err
	}
	if err := validateSource(in.Source); err != nil {
		return blackboard.WorkbenchChallenge{}, false, err
	}
	if strings.TrimSpace(in.SourceID) == "" {
		return blackboard.WorkbenchChallenge{}, false, fmt.Errorf("%w: challenge source_id is required", ErrInvalidInput)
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

// ArchiveProject marks a project archived with a revision bump.
func (s *Service) ArchiveProject(id string) (blackboard.Project, error) {
	project, found, err := s.store.GetProject(id)
	if err != nil {
		return blackboard.Project{}, err
	}
	if !found {
		return blackboard.Project{}, fmt.Errorf("%w: %s", ErrUnknownProject, id)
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
	}); err != nil {
		return blackboard.Project{}, err
	}
	return project, nil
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
