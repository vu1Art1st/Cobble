package secretstore

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"cobble/internal/blackboard"
)

// Store persists sealed secret values. It never returns ciphertext to callers and
// never writes plaintext to the database.
type Store struct {
	board *blackboard.Blackboard
	key   MasterKey
}

// New builds a store over one blackboard database and master key.
func New(board *blackboard.Blackboard, key MasterKey) *Store {
	return &Store{board: board, key: key}
}

// Fingerprint identifies the master key in use, so an operator can tell whether
// a rotation of the key rather than of a value is required.
func (s *Store) Fingerprint() string {
	return s.key.Fingerprint()
}

// Set stores a new version of a secret, creating it when it does not exist yet.
// The returned record contains no plaintext.
func (s *Store) Set(name, value, hint, scope string) (blackboard.SecretRecord, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return blackboard.SecretRecord{}, fmt.Errorf("%w: secret name is required", ErrInvalidInput)
	}
	if value == "" {
		return blackboard.SecretRecord{}, fmt.Errorf("%w: secret value is empty", ErrInvalidInput)
	}
	if scope == "" {
		scope = "platform"
	}
	if !validScope(scope) {
		return blackboard.SecretRecord{}, fmt.Errorf("%w: unknown scope %q", ErrInvalidInput, scope)
	}

	now := blackboard.WorkbenchNow()
	record, found, err := s.board.GetSecret(trimmed)
	if err != nil {
		return blackboard.SecretRecord{}, err
	}
	if !found {
		record = blackboard.SecretRecord{
			Name: trimmed, Hint: hint, Scope: scope, Status: "active",
			KeyFingerprint: s.key.Fingerprint(), CreatedAt: now,
		}
	}
	if hint != "" {
		record.Hint = hint
	}
	next, err := s.nextVersion(trimmed)
	if err != nil {
		return blackboard.SecretRecord{}, err
	}
	nonce, ciphertext, err := s.key.Seal(trimmed, next, []byte(value))
	if err != nil {
		return blackboard.SecretRecord{}, err
	}
	record.CurrentVersion = next
	record.Status = "active"
	record.UpdatedAt = now

	if !found {
		if err := s.board.InsertSecret(record); err != nil {
			return blackboard.SecretRecord{}, err
		}
	}
	if err := s.board.InsertSecretVersion(blackboard.SecretVersionRecord{
		Name: trimmed, Version: next, Nonce: nonce, Ciphertext: ciphertext, CreatedAt: now,
	}); err != nil {
		return blackboard.SecretRecord{}, err
	}
	if found {
		if err := s.board.UpdateSecret(record); err != nil {
			return blackboard.SecretRecord{}, err
		}
	}
	return record, nil
}

// Rotate appends a new version to an existing secret.
func (s *Store) Rotate(name, value, hint string) (blackboard.SecretRecord, error) {
	record, found, err := s.board.GetSecret(strings.TrimSpace(name))
	if err != nil {
		return blackboard.SecretRecord{}, err
	}
	if !found {
		return blackboard.SecretRecord{}, fmt.Errorf("%w: %q", ErrUnknownSecret, name)
	}
	return s.Set(record.Name, value, hint, record.Scope)
}

// Get decrypts the current version of one secret.
func (s *Store) Get(name string) ([]byte, blackboard.SecretRecord, error) {
	record, found, err := s.board.GetSecret(strings.TrimSpace(name))
	if err != nil {
		return nil, blackboard.SecretRecord{}, err
	}
	if !found {
		return nil, blackboard.SecretRecord{}, fmt.Errorf("%w: %q", ErrUnknownSecret, name)
	}
	value, err := s.decrypt(record.Name, record.CurrentVersion)
	if err != nil {
		return nil, record, err
	}
	return value, record, nil
}

// Metadata returns the visible metadata of one secret.
func (s *Store) Metadata(name string) (blackboard.SecretRecord, error) {
	record, found, err := s.board.GetSecret(strings.TrimSpace(name))
	if err != nil {
		return blackboard.SecretRecord{}, err
	}
	if !found {
		return blackboard.SecretRecord{}, fmt.Errorf("%w: %q", ErrUnknownSecret, name)
	}
	return record, nil
}

// List returns the metadata of every secret. No value is decrypted.
func (s *Store) List() ([]blackboard.SecretRecord, error) {
	return s.board.ListSecrets()
}

// Versions lists the stored version numbers of one secret, newest first.
func (s *Store) Versions(name string) ([]int64, error) {
	records, err := s.board.ListSecretVersions(strings.TrimSpace(name))
	if err != nil {
		return nil, err
	}
	versions := make([]int64, 0, len(records))
	for _, record := range records {
		versions = append(versions, record.Version)
	}
	return versions, nil
}

// Rollback points one secret back at an earlier version. The ciphertext is kept,
// so the rollback is reversible by rolling forward again.
func (s *Store) Rollback(name string, version int64) (blackboard.SecretRecord, error) {
	record, found, err := s.board.GetSecret(strings.TrimSpace(name))
	if err != nil {
		return blackboard.SecretRecord{}, err
	}
	if !found {
		return blackboard.SecretRecord{}, fmt.Errorf("%w: %q", ErrUnknownSecret, name)
	}
	if _, ok, err := s.board.GetSecretVersion(record.Name, version); err != nil {
		return blackboard.SecretRecord{}, err
	} else if !ok {
		return blackboard.SecretRecord{}, fmt.Errorf("%w: %q has no version %d",
			ErrInvalidInput, record.Name, version)
	}
	// Prove the target still decrypts before publishing it as the current value.
	if _, err := s.decrypt(record.Name, version); err != nil {
		return blackboard.SecretRecord{}, err
	}
	record.CurrentVersion = version
	record.UpdatedAt = blackboard.WorkbenchNow()
	if err := s.board.UpdateSecret(record); err != nil {
		return blackboard.SecretRecord{}, err
	}
	return record, nil
}

// Delete removes a secret. A referenced secret is refused unless force is set,
// and the error names every owner that still depends on it.
func (s *Store) Delete(name string, force bool) error {
	record, found, err := s.board.GetSecret(strings.TrimSpace(name))
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("%w: %q", ErrUnknownSecret, name)
	}
	if !force {
		references, err := s.board.ListSecretReferences(record.Name)
		if err != nil {
			return err
		}
		if len(references) > 0 {
			return fmt.Errorf("%w: %q is used by %s",
				ErrSecretReferenced, record.Name, describeReferences(references))
		}
	}
	return s.board.DeleteSecret(record.Name)
}

// AddReference records that one owner depends on a secret, so a later delete can
// report it instead of silently breaking the owner.
func (s *Store) AddReference(name, ownerKind, ownerID string) error {
	record, err := s.Metadata(name)
	if err != nil {
		return err
	}
	if strings.TrimSpace(ownerKind) == "" || strings.TrimSpace(ownerID) == "" {
		return fmt.Errorf("%w: reference needs an owner kind and id", ErrInvalidInput)
	}
	return s.board.UpsertSecretReference(blackboard.SecretReference{
		Name: record.Name, OwnerKind: ownerKind, OwnerID: ownerID,
		CreatedAt: blackboard.WorkbenchNow(),
	})
}

// RemoveReference drops one owner's dependency on a secret.
func (s *Store) RemoveReference(name, ownerKind, ownerID string) error {
	return s.board.DeleteSecretReference(strings.TrimSpace(name), ownerKind, ownerID)
}

// References lists the owners that depend on one secret.
func (s *Store) References(name string) ([]blackboard.SecretReference, error) {
	record, err := s.Metadata(name)
	if err != nil {
		return nil, err
	}
	return s.board.ListSecretReferences(record.Name)
}

// Check reports whether a secret's current version still decrypts with the
// loaded master key. It is the health signal the control plane mirrors.
func (s *Store) Check(name string) error {
	record, err := s.Metadata(name)
	if err != nil {
		return err
	}
	if record.Status != "active" {
		return fmt.Errorf("%w: %q is %s", ErrUnreadable, record.Name, record.Status)
	}
	_, err = s.decrypt(record.Name, record.CurrentVersion)
	return err
}

// AllChecks reports the health of every stored secret by name.
func (s *Store) AllChecks() (map[string]string, error) {
	records, err := s.List()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(records))
	for _, record := range records {
		names = append(names, record.Name)
	}
	sort.Strings(names)
	health := make(map[string]string, len(names))
	for _, name := range names {
		if err := s.Check(name); err != nil {
			health[name] = "unreadable"
			continue
		}
		health[name] = "ok"
	}
	return health, nil
}

func (s *Store) nextVersion(name string) (int64, error) {
	records, err := s.board.ListSecretVersions(name)
	if err != nil {
		return 0, err
	}
	next := int64(1)
	for _, record := range records {
		if record.Version >= next {
			next = record.Version + 1
		}
	}
	return next, nil
}

func (s *Store) decrypt(name string, version int64) ([]byte, error) {
	if version <= 0 {
		return nil, fmt.Errorf("%w: %q has no current version", ErrUnreadable, name)
	}
	stored, ok, err := s.board.GetSecretVersion(name, version)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: %q has no version %d", ErrUnreadable, name, version)
	}
	return s.key.Open(name, version, stored.Nonce, stored.Ciphertext)
}

func validScope(scope string) bool {
	switch scope {
	case "platform", "mcp", "model", "other":
		return true
	default:
		return false
	}
}

func describeReferences(references []blackboard.SecretReference) string {
	owners := make([]string, 0, len(references))
	for _, reference := range references {
		owners = append(owners, reference.OwnerKind+":"+reference.OwnerID)
	}
	sort.Strings(owners)
	return strings.Join(owners, ", ")
}

// IsUnreadable reports whether an error is a failed decryption or a missing
// value, which the caller should surface as a health problem rather than a bug.
func IsUnreadable(err error) bool {
	return errors.Is(err, ErrUnreadable)
}
