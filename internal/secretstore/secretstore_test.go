package secretstore

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cobble/internal/blackboard"

	_ "modernc.org/sqlite"
)

func newStore(t *testing.T, key MasterKey) (*Store, *blackboard.Blackboard) {
	t.Helper()
	board, err := blackboard.Open(filepath.Join(t.TempDir(), "secret.db"))
	if err != nil {
		t.Fatalf("open blackboard: %v", err)
	}
	t.Cleanup(func() { board.Close() })
	return New(board, key), board
}

// rawDatabase opens a second connection to the same file. Tests use it the way an
// operator with a copy of the database would: plain SQL, no store code.
func rawDatabase(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func corruptCiphertext(t *testing.T, db *sql.DB, name string) {
	t.Helper()
	if _, err := db.Exec(
		"UPDATE secret_versions SET ciphertext = X'00' WHERE name = ?", name,
	); err != nil {
		t.Fatalf("corrupt ciphertext: %v", err)
	}
}

func testKey(t *testing.T, label string) MasterKey {
	t.Helper()
	// 32 deterministic bytes; the label only varies the content.
	raw := make([]byte, KeySize)
	copy(raw, []byte(label))
	key, err := ParseMasterKey(hexEncode(raw))
	if err != nil {
		t.Fatalf("parse key: %v", err)
	}
	return key
}

func hexEncode(raw []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(raw)*2)
	for _, b := range raw {
		out = append(out, digits[b>>4], digits[b&0x0f])
	}
	return string(out)
}

func TestSetAndGetRoundTrip(t *testing.T) {
	key := testKey(t, "master-key-one")
	store, _ := newStore(t, key)

	record, err := store.Set("platform.api_key", "super-secret-value", "first 4: supe", "platform")
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	if record.CurrentVersion != 1 || record.KeyFingerprint != key.Fingerprint() {
		t.Fatalf("unexpected record: %+v", record)
	}

	value, _, err := store.Get("platform.api_key")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if string(value) != "super-secret-value" {
		t.Fatalf("value = %q", value)
	}
}

func TestPlaintextNeverReachesTheDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret.db")
	board, err := blackboard.Open(path)
	if err != nil {
		t.Fatalf("open blackboard: %v", err)
	}
	defer board.Close()
	store := New(board, testKey(t, "master-key-one"))
	const plaintext = "plaintext-must-not-be-stored"
	if _, err := store.Set("platform.api_key", plaintext, "hint", "platform"); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := store.AddReference("platform.api_key", "configuration", "cfg_1"); err != nil {
		t.Fatalf("reference: %v", err)
	}

	raw := rawDatabase(t, path)
	rows, err := raw.Query(
		"SELECT name, hint, scope, status, key_fingerprint FROM secrets",
	)
	if err != nil {
		t.Fatalf("query secrets: %v", err)
	}
	defer rows.Close()
	dumped := make([]string, 0)
	for rows.Next() {
		var name, hint, scope, status, fingerprint string
		if err := rows.Scan(&name, &hint, &scope, &status, &fingerprint); err != nil {
			t.Fatalf("scan: %v", err)
		}
		dumped = append(dumped, name, hint, scope, status, fingerprint)
	}
	var nonce, ciphertext string
	if err := raw.QueryRow(
		"SELECT hex(nonce), hex(ciphertext) FROM secret_versions",
	).Scan(&nonce, &ciphertext); err != nil {
		t.Fatalf("query ciphertext: %v", err)
	}
	dumped = append(dumped, nonce, ciphertext)
	var ownerKind, ownerID string
	if err := raw.QueryRow(
		"SELECT owner_kind, owner_id FROM secret_references",
	).Scan(&ownerKind, &ownerID); err != nil {
		t.Fatalf("query reference: %v", err)
	}
	dumped = append(dumped, ownerKind, ownerID)

	combined := strings.Join(dumped, "|")
	if strings.Contains(combined, plaintext) {
		t.Fatalf("plaintext leaked into the database: %s", combined)
	}
	if ciphertext == "" || nonce == "" {
		t.Fatal("expected a stored nonce and ciphertext")
	}
	// The hint is deliberately human-readable; the value must not be.
	if !strings.Contains(combined, "hint") {
		t.Fatalf("hint was not stored: %s", combined)
	}
}

func TestWrongMasterKeyFailsClosed(t *testing.T) {
	store, board := newStore(t, testKey(t, "master-key-one"))
	if _, err := store.Set("platform.api_key", "super-secret-value", "", "platform"); err != nil {
		t.Fatalf("set: %v", err)
	}

	other := New(board, testKey(t, "master-key-two"))
	if _, _, err := other.Get("platform.api_key"); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("wrong key error = %v, want ErrUnreadable", err)
	}
	if err := other.Check("platform.api_key"); err == nil {
		t.Fatal("health check passed with the wrong key")
	}
}

func TestCorruptedCiphertextFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret.db")
	board, err := blackboard.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer board.Close()
	store := New(board, testKey(t, "master-key-one"))
	if _, err := store.Set("platform.api_key", "super-secret-value", "", "platform"); err != nil {
		t.Fatalf("set: %v", err)
	}
	corruptCiphertext(t, rawDatabase(t, path), "platform.api_key")
	if _, _, err := store.Get("platform.api_key"); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("corrupted ciphertext error = %v, want ErrUnreadable", err)
	}
}

func TestCiphertextIsBoundToNameAndVersion(t *testing.T) {
	key := testKey(t, "master-key-one")
	nonce, ciphertext, err := key.Seal("platform.api_key", 1, []byte("value"))
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if _, err := key.Open("platform.other_key", 1, nonce, ciphertext); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("cross-name open = %v, want ErrUnreadable", err)
	}
	if _, err := key.Open("platform.api_key", 2, nonce, ciphertext); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("cross-version open = %v, want ErrUnreadable", err)
	}
}

func TestRotateKeepsHistoryAndRollbackRestores(t *testing.T) {
	store, _ := newStore(t, testKey(t, "master-key-one"))
	if _, err := store.Set("platform.api_key", "first-value", "", "platform"); err != nil {
		t.Fatalf("set: %v", err)
	}
	rotated, err := store.Rotate("platform.api_key", "second-value", "")
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if rotated.CurrentVersion != 2 {
		t.Fatalf("rotated version = %d, want 2", rotated.CurrentVersion)
	}
	value, _, err := store.Get("platform.api_key")
	if err != nil || string(value) != "second-value" {
		t.Fatalf("after rotate: value=%q err=%v", value, err)
	}

	rolled, err := store.Rollback("platform.api_key", 1)
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if rolled.CurrentVersion != 1 {
		t.Fatalf("rolled version = %d, want 1", rolled.CurrentVersion)
	}
	value, _, err = store.Get("platform.api_key")
	if err != nil || string(value) != "first-value" {
		t.Fatalf("after rollback: value=%q err=%v", value, err)
	}
	versions, err := store.Versions("platform.api_key")
	if err != nil || len(versions) != 2 {
		t.Fatalf("versions = %v err=%v, want two retained", versions, err)
	}

	// Rolling forward again works: the history was not consumed.
	if _, err := store.Rollback("platform.api_key", 2); err != nil {
		t.Fatalf("roll forward: %v", err)
	}
}

func TestSecretsSurviveRestart(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "secret.db")
	key := testKey(t, "master-key-one")

	board, err := blackboard.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := New(board, key).Set("platform.api_key", "survives", "", "platform"); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := board.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened, err := blackboard.Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	value, _, err := New(reopened, key).Get("platform.api_key")
	if err != nil {
		t.Fatalf("get after restart: %v", err)
	}
	if string(value) != "survives" {
		t.Fatalf("value after restart = %q", value)
	}
}

func TestDeleteIsRefusedWhileReferenced(t *testing.T) {
	store, _ := newStore(t, testKey(t, "master-key-one"))
	if _, err := store.Set("platform.api_key", "value", "", "platform"); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := store.AddReference("platform.api_key", "configuration", "cfg_1"); err != nil {
		t.Fatalf("add reference: %v", err)
	}
	err := store.Delete("platform.api_key", false)
	if !errors.Is(err, ErrSecretReferenced) {
		t.Fatalf("delete error = %v, want ErrSecretReferenced", err)
	}
	if !strings.Contains(err.Error(), "configuration:cfg_1") {
		t.Fatalf("delete error does not name the owner: %v", err)
	}
	if err := store.RemoveReference("platform.api_key", "configuration", "cfg_1"); err != nil {
		t.Fatalf("remove reference: %v", err)
	}
	if err := store.Delete("platform.api_key", false); err != nil {
		t.Fatalf("delete after removing the reference: %v", err)
	}
	if _, err := store.Metadata("platform.api_key"); !errors.Is(err, ErrUnknownSecret) {
		t.Fatalf("metadata after delete = %v, want ErrUnknownSecret", err)
	}
}

func TestUnknownSecretAndInvalidInput(t *testing.T) {
	store, _ := newStore(t, testKey(t, "master-key-one"))
	if _, err := store.Rotate("missing", "value", ""); !errors.Is(err, ErrUnknownSecret) {
		t.Fatalf("rotate unknown = %v", err)
	}
	if _, err := store.Set("platform.api_key", "", "", "platform"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty value = %v", err)
	}
	if _, err := store.Set("platform.api_key", "value", "", "nonsense"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("bad scope = %v", err)
	}
	if _, err := store.Rollback("platform.api_key", 9); !errors.Is(err, ErrUnknownSecret) {
		t.Fatalf("rollback unknown = %v", err)
	}
}

func TestMasterKeyFileLifecycle(t *testing.T) {
	directory := t.TempDir()
	keyPath := filepath.Join(directory, "keys", "master.key")

	created, err := LoadOrCreateMasterKey("", keyPath)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if permissions := info.Mode().Perm(); permissions != 0o600 {
		t.Fatalf("key file permissions = %04o, want 0600", permissions)
	}
	reloaded, err := LoadOrCreateMasterKey("", keyPath)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if created.Fingerprint() != reloaded.Fingerprint() {
		t.Fatal("reloading the key file produced a different key")
	}
	if created.Fingerprint() == testKey(t, "master-key-one").Fingerprint() {
		t.Fatal("generated key collided with a fixed test key")
	}

	// The environment value wins and does not touch the key file.
	environmentHex := hexEncode([]byte("environment-key-that-is-32-bytes"))
	environment, err := ParseMasterKey(environmentHex)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	fromEnvironment, err := LoadOrCreateMasterKey(environmentHex, keyPath)
	if err != nil {
		t.Fatalf("environment key: %v", err)
	}
	if fromEnvironment.Fingerprint() != environment.Fingerprint() {
		t.Fatal("environment key was not used")
	}

	// A world-readable key file is refused rather than trusted.
	loose := filepath.Join(directory, "loose.key")
	if err := os.WriteFile(loose, []byte(hexEncode(make([]byte, KeySize))), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := LoadOrCreateMasterKey("", loose); !errors.Is(err, ErrKeyPermissions) {
		t.Fatalf("loose key = %v, want ErrKeyPermissions", err)
	}

	if _, err := LoadOrCreateMasterKey("", ""); !errors.Is(err, ErrNoMasterKey) {
		t.Fatalf("empty path = %v, want ErrNoMasterKey", err)
	}
	if _, err := ParseMasterKey("too-short"); !errors.Is(err, ErrKeyMalformed) {
		t.Fatalf("short key = %v, want ErrKeyMalformed", err)
	}
}

func TestAllChecksReportsHealth(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret.db")
	board, err := blackboard.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer board.Close()
	store := New(board, testKey(t, "master-key-one"))
	if _, err := store.Set("platform.api_key", "value", "", "platform"); err != nil {
		t.Fatalf("set: %v", err)
	}
	health, err := store.AllChecks()
	if err != nil {
		t.Fatalf("checks: %v", err)
	}
	if health["platform.api_key"] != "ok" {
		t.Fatalf("health = %v", health)
	}
	corruptCiphertext(t, rawDatabase(t, path), "platform.api_key")
	health, err = store.AllChecks()
	if err != nil {
		t.Fatalf("checks: %v", err)
	}
	if health["platform.api_key"] != "unreadable" {
		t.Fatalf("health after corruption = %v", health)
	}
	if !IsUnreadable(ErrUnreadable) {
		t.Fatal("IsUnreadable did not recognize its own sentinel")
	}
}
