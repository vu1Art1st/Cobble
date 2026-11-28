// Package secretstore keeps credentials out of the control plane. Cobble core
// holds the ciphertext and the AES-256 master key; callers receive either a value
// they asked for explicitly or reference metadata that never contains plaintext.
//
// Cryptography is limited to the standard library's AES-GCM: no hand-rolled
// construction. Each value is sealed with a fresh random nonce and with the
// secret name and version as associated data, so a ciphertext moved to another
// name or version fails to authenticate instead of silently decrypting.
package secretstore

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// KeySize is the AES-256 key length; the store accepts nothing else.
const KeySize = 32

// Sentinel errors. The control plane maps these onto stable API codes.
var (
	ErrNoMasterKey      = errors.New("secretstore: no master key")
	ErrKeyPermissions   = errors.New("secretstore: master key file permissions are too open")
	ErrKeyMalformed     = errors.New("secretstore: master key is not 32 bytes")
	ErrUnknownSecret    = errors.New("secretstore: unknown secret")
	ErrSecretReferenced = errors.New("secretstore: secret is still referenced")
	ErrUnreadable       = errors.New("secretstore: secret could not be decrypted")
	ErrInvalidInput     = errors.New("secretstore: invalid input")
)

// MasterKey is the AES-256 key, held only by Cobble core.
type MasterKey struct {
	key [KeySize]byte
}

// Fingerprint is a short, non-reversible identifier that is safe to store and
// display next to a secret hint.
func (k MasterKey) Fingerprint() string {
	sum := sha256.Sum256(k.key[:])
	return hex.EncodeToString(sum[:8])
}

// Zero wipes the key material from this value.
func (k *MasterKey) Zero() {
	for index := range k.key {
		k.key[index] = 0
	}
}

// ParseMasterKey accepts exactly 32 bytes encoded as hex or base64.
func ParseMasterKey(value string) (MasterKey, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return MasterKey{}, fmt.Errorf("%w: value is empty", ErrNoMasterKey)
	}
	raw, err := hex.DecodeString(trimmed)
	if err != nil || len(raw) != KeySize {
		decoded, decodeErr := base64.StdEncoding.DecodeString(trimmed)
		if decodeErr != nil || len(decoded) != KeySize {
			return MasterKey{}, fmt.Errorf("%w: expected 32 bytes as hex or base64", ErrKeyMalformed)
		}
		raw = decoded
	}
	var key MasterKey
	copy(key.key[:], raw)
	return key, nil
}

// LoadOrCreateMasterKey resolves the process master key. An explicit environment
// value wins and never touches disk; otherwise the key file is read, or created
// with 0600 permissions on first use. A key file readable by group or others is
// refused rather than trusted.
func LoadOrCreateMasterKey(environmentValue, keyPath string) (MasterKey, error) {
	if strings.TrimSpace(environmentValue) != "" {
		return ParseMasterKey(environmentValue)
	}
	if strings.TrimSpace(keyPath) == "" {
		return MasterKey{}, fmt.Errorf("%w: no key path configured", ErrNoMasterKey)
	}
	info, err := os.Stat(keyPath)
	switch {
	case err == nil:
		if permissions := info.Mode().Perm(); permissions&0o077 != 0 {
			return MasterKey{}, fmt.Errorf("%w: %s is %04o, want 0600",
				ErrKeyPermissions, keyPath, permissions)
		}
		raw, readErr := os.ReadFile(keyPath)
		if readErr != nil {
			return MasterKey{}, readErr
		}
		return ParseMasterKey(string(raw))
	case !os.IsNotExist(err):
		return MasterKey{}, err
	}

	if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
		return MasterKey{}, err
	}
	raw := make([]byte, KeySize)
	if _, err := io.ReadFull(rand.Reader, raw); err != nil {
		return MasterKey{}, err
	}
	file, err := os.OpenFile(keyPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if os.IsExist(err) {
			// Another process created it first; read what it wrote.
			return LoadOrCreateMasterKey("", keyPath)
		}
		return MasterKey{}, err
	}
	if _, err := file.WriteString(hex.EncodeToString(raw) + "\n"); err != nil {
		_ = file.Close()
		return MasterKey{}, err
	}
	if err := file.Close(); err != nil {
		return MasterKey{}, err
	}
	var key MasterKey
	copy(key.key[:], raw)
	return key, nil
}

// Seal encrypts one secret value for a name and version, returning a fresh nonce
// and the ciphertext.
func (k MasterKey) Seal(name string, version int64, plaintext []byte) ([]byte, []byte, error) {
	aead, err := k.aead()
	if err != nil {
		return nil, nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, err
	}
	return nonce, aead.Seal(nil, nonce, plaintext, associatedData(name, version)), nil
}

// Open decrypts one stored value or fails closed.
func (k MasterKey) Open(name string, version int64, nonce, ciphertext []byte) ([]byte, error) {
	aead, err := k.aead()
	if err != nil {
		return nil, err
	}
	if len(nonce) != aead.NonceSize() {
		return nil, fmt.Errorf("%w: nonce has the wrong size", ErrUnreadable)
	}
	plaintext, err := aead.Open(nil, nonce, ciphertext, associatedData(name, version))
	if err != nil {
		return nil, fmt.Errorf("%w: authentication failed for %q version %d", ErrUnreadable, name, version)
	}
	return plaintext, nil
}

func (k MasterKey) aead() (cipher.AEAD, error) {
	block, err := aes.NewCipher(k.key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func associatedData(name string, version int64) []byte {
	return []byte(fmt.Sprintf("cobble-secret\x00%s\x00%d", name, version))
}
