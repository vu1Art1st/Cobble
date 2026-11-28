package blackboard

import (
	"database/sql"
	"fmt"
)

// This file owns the durable secret store tables (backend Phase 3B). Cobble core
// holds the ciphertext and the master key; the control plane holds only
// references, hints and health, so a BFF database dump never yields a credential.
//
// Nothing here decrypts: internal/secretstore owns the AEAD. This file is only
// the persistence shape.

// currentSchemaVersion is the newest schema this package migrates to.
const currentSchemaVersion = "15"

const secretStoreSchema = `
CREATE TABLE IF NOT EXISTS secrets (
    name             TEXT PRIMARY KEY,
    schema_version   TEXT NOT NULL DEFAULT '1.0',
    hint             TEXT NOT NULL DEFAULT '',
    scope            TEXT NOT NULL DEFAULT 'platform',
    current_version  INTEGER NOT NULL DEFAULT 0 CHECK (current_version >= 0),
    status           TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'revoked')),
    key_fingerprint  TEXT NOT NULL DEFAULT '',
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS secret_versions (
    name          TEXT NOT NULL REFERENCES secrets (name) ON DELETE CASCADE,
    version       INTEGER NOT NULL CHECK (version >= 1),
    nonce         BLOB NOT NULL,
    ciphertext    BLOB NOT NULL,
    created_at    TEXT NOT NULL,
    PRIMARY KEY (name, version)
);

CREATE TABLE IF NOT EXISTS secret_references (
    name          TEXT NOT NULL,
    owner_kind    TEXT NOT NULL,
    owner_id      TEXT NOT NULL,
    created_at    TEXT NOT NULL,
    PRIMARY KEY (name, owner_kind, owner_id)
);

CREATE INDEX IF NOT EXISTS secret_references_owner_idx
    ON secret_references (owner_kind, owner_id);
`

// SecretRecord is the control-plane-visible part of a stored secret: no
// ciphertext and no key material.
type SecretRecord struct {
	Name           string
	SchemaVersion  string
	Hint           string
	Scope          string
	CurrentVersion int64
	Status         string
	KeyFingerprint string
	CreatedAt      string
	UpdatedAt      string
}

// SecretVersionRecord is one stored ciphertext revision.
type SecretVersionRecord struct {
	Name       string
	Version    int64
	Nonce      []byte
	Ciphertext []byte
	CreatedAt  string
}

// SecretReference names one owner that depends on a secret.
type SecretReference struct {
	Name      string
	OwnerKind string
	OwnerID   string
	CreatedAt string
}

func (b *Blackboard) migrateV15() error {
	if _, err := b.db.Exec(secretStoreSchema); err != nil {
		return fmt.Errorf("migrate v15 secret store: %w", err)
	}
	if _, err := b.db.Exec(`UPDATE meta SET value=? WHERE key='schema_version'`, currentSchemaVersion); err != nil {
		return err
	}
	return nil
}

const secretColumns = `name, schema_version, hint, scope, current_version, status,
	key_fingerprint, created_at, updated_at`

func scanSecret(row interface{ Scan(...any) error }) (SecretRecord, error) {
	var record SecretRecord
	err := row.Scan(&record.Name, &record.SchemaVersion, &record.Hint, &record.Scope,
		&record.CurrentVersion, &record.Status, &record.KeyFingerprint,
		&record.CreatedAt, &record.UpdatedAt)
	return record, err
}

// GetSecret reads the visible metadata of one secret.
func (b *Blackboard) GetSecret(name string) (SecretRecord, bool, error) {
	row := b.db.QueryRow(`SELECT `+secretColumns+` FROM secrets WHERE name=?`, name)
	record, err := scanSecret(row)
	if err == sql.ErrNoRows {
		return SecretRecord{}, false, nil
	}
	if err != nil {
		return SecretRecord{}, false, err
	}
	return record, true, nil
}

// ListSecrets lists visible secret metadata ordered by name.
func (b *Blackboard) ListSecrets() ([]SecretRecord, error) {
	rows, err := b.db.Query(`SELECT ` + secretColumns + ` FROM secrets ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := make([]SecretRecord, 0)
	for rows.Next() {
		record, err := scanSecret(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

// InsertSecret creates one secret row.
func (b *Blackboard) InsertSecret(record SecretRecord) error {
	_, err := b.db.Exec(`INSERT INTO secrets (`+secretColumns+`)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		record.Name, defaultSchemaVersion(record.SchemaVersion), record.Hint, record.Scope,
		record.CurrentVersion, record.Status, record.KeyFingerprint,
		record.CreatedAt, record.UpdatedAt)
	return err
}

// UpdateSecret writes the mutable metadata of one secret.
func (b *Blackboard) UpdateSecret(record SecretRecord) error {
	_, err := b.db.Exec(`UPDATE secrets SET hint=?, scope=?, current_version=?, status=?,
		key_fingerprint=?, updated_at=? WHERE name=?`,
		record.Hint, record.Scope, record.CurrentVersion, record.Status,
		record.KeyFingerprint, record.UpdatedAt, record.Name)
	return err
}

// DeleteSecret removes one secret and, by cascade, its versions and references.
func (b *Blackboard) DeleteSecret(name string) error {
	if _, err := b.db.Exec(`DELETE FROM secret_references WHERE name=?`, name); err != nil {
		return err
	}
	if _, err := b.db.Exec(`DELETE FROM secret_versions WHERE name=?`, name); err != nil {
		return err
	}
	_, err := b.db.Exec(`DELETE FROM secrets WHERE name=?`, name)
	return err
}

// InsertSecretVersion stores one ciphertext revision.
func (b *Blackboard) InsertSecretVersion(record SecretVersionRecord) error {
	_, err := b.db.Exec(`INSERT INTO secret_versions (name, version, nonce, ciphertext, created_at)
		VALUES (?,?,?,?,?)`,
		record.Name, record.Version, record.Nonce, record.Ciphertext, record.CreatedAt)
	return err
}

// GetSecretVersion reads one ciphertext revision.
func (b *Blackboard) GetSecretVersion(name string, version int64) (SecretVersionRecord, bool, error) {
	var record SecretVersionRecord
	err := b.db.QueryRow(`SELECT name, version, nonce, ciphertext, created_at
		FROM secret_versions WHERE name=? AND version=?`, name, version).
		Scan(&record.Name, &record.Version, &record.Nonce, &record.Ciphertext, &record.CreatedAt)
	if err == sql.ErrNoRows {
		return SecretVersionRecord{}, false, nil
	}
	if err != nil {
		return SecretVersionRecord{}, false, err
	}
	return record, true, nil
}

// ListSecretVersions lists ciphertext revisions newest first.
func (b *Blackboard) ListSecretVersions(name string) ([]SecretVersionRecord, error) {
	rows, err := b.db.Query(`SELECT name, version, nonce, ciphertext, created_at
		FROM secret_versions WHERE name=? ORDER BY version DESC`, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := make([]SecretVersionRecord, 0)
	for rows.Next() {
		var record SecretVersionRecord
		if err := rows.Scan(&record.Name, &record.Version, &record.Nonce,
			&record.Ciphertext, &record.CreatedAt); err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

// CountSecretVersions counts stored revisions of one secret.
func (b *Blackboard) CountSecretVersions(name string) (int64, error) {
	var count int64
	err := b.db.QueryRow(`SELECT count(*) FROM secret_versions WHERE name=?`, name).Scan(&count)
	return count, err
}

// UpsertSecretReference records that one owner depends on a secret.
func (b *Blackboard) UpsertSecretReference(reference SecretReference) error {
	_, err := b.db.Exec(`INSERT INTO secret_references (name, owner_kind, owner_id, created_at)
		VALUES (?,?,?,?)
		ON CONFLICT (name, owner_kind, owner_id) DO UPDATE SET created_at=excluded.created_at`,
		reference.Name, reference.OwnerKind, reference.OwnerID, reference.CreatedAt)
	return err
}

// DeleteSecretReference removes one owner's dependency on a secret.
func (b *Blackboard) DeleteSecretReference(name, ownerKind, ownerID string) error {
	_, err := b.db.Exec(`DELETE FROM secret_references
		WHERE name=? AND owner_kind=? AND owner_id=?`, name, ownerKind, ownerID)
	return err
}

// ListSecretReferences lists the owners that depend on one secret.
func (b *Blackboard) ListSecretReferences(name string) ([]SecretReference, error) {
	rows, err := b.db.Query(`SELECT name, owner_kind, owner_id, created_at
		FROM secret_references WHERE name=? ORDER BY owner_kind, owner_id`, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := make([]SecretReference, 0)
	for rows.Next() {
		var reference SecretReference
		if err := rows.Scan(&reference.Name, &reference.OwnerKind, &reference.OwnerID,
			&reference.CreatedAt); err != nil {
			return nil, err
		}
		records = append(records, reference)
	}
	return records, rows.Err()
}
