package platform

import (
	"crypto/md5"
	"encoding/hex"
	"strings"
)

// loginSalt is fixed by the platform's official login algorithm.
const loginSalt = "ebc49f119ffc96b22a4e6994a99175b5"

// LoginDigest computes the platform's login password digest:
//
//	pass = MD5(MD5(lowercase(uid)) + salt + password)
//
// The result is a 32-char lowercase hex string, matching the server contract.
func LoginDigest(uid, password string) string {
	inner := md5.Sum([]byte(strings.ToLower(uid)))
	data := hex.EncodeToString(inner[:]) + loginSalt + password
	sum := md5.Sum([]byte(data))
	return hex.EncodeToString(sum[:])
}
