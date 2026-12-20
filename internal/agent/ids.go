package agent

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// newID returns a short random identifier with a stable prefix.
func newID(prefix string) string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return prefix + "-" + time.Now().Format("20060102150405.000000")
	}
	return prefix + "-" + hex.EncodeToString(buf[:])
}

func sha256HexBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func sha256HexString(s string) string { return sha256HexBytes([]byte(s)) }

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func truncateText(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	// keep head and tail so the model still sees the tail error/output
	half := max / 2
	return s[:half] + "\n...[truncated]...\n" + s[len(s)-half:]
}
