package password

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	memoryKiB   = 19 * 1024
	iterations  = 2
	parallelism = 1
)

var parameters = fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$", argon2.Version, memoryKiB, iterations, parallelism)

func Hash(value string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	digest := argon2.IDKey([]byte(value), salt, iterations, memoryKiB, parallelism, 32)
	return parameters + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(digest), nil
}

func Verify(value, hash string) bool {
	salt := make([]byte, 16)
	expected := make([]byte, 32)
	// Run the same amount of work for accounts that do not exist.
	valid := false
	if data, ok := strings.CutPrefix(hash, parameters); ok {
		saltText, digestText, found := strings.Cut(data, "$")
		decodedSalt, saltErr := base64.RawStdEncoding.DecodeString(saltText)
		decodedDigest, digestErr := base64.RawStdEncoding.DecodeString(digestText)
		if found && saltErr == nil && digestErr == nil && len(decodedSalt) == len(salt) && len(decodedDigest) == len(expected) {
			salt = decodedSalt
			expected = decodedDigest
			valid = true
		}
	}
	actual := argon2.IDKey([]byte(value), salt, iterations, memoryKiB, parallelism, 32)
	return subtle.ConstantTimeCompare(actual, expected) == 1 && valid
}
