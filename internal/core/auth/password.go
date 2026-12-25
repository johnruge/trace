package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Argon2id is deliberately slow and memory-hungry, which makes guessing
// passwords from a stolen hash expensive. Changing these needs a new prefix.
const (
	hashPrefix  = "argon2id-1"
	argonTime   = 3
	argonMemory = 64 * 1024 // KiB
	argonLanes  = 2
	keyLen      = 32
	saltLen     = 16

	MinPasswordLen = 12
	maxPasswordLen = 256
)

// HashPassword returns a value safe to keep in .env. It avoids "$", which
// Docker Compose would try to expand as a variable.
func HashPassword(password string) (string, error) {
	if len(password) < MinPasswordLen || len(password) > maxPasswordLen {
		return "", errors.New("the password must be 12 to 256 characters")
	}
	salt := make([]byte, saltLen)
	rand.Read(salt)
	enc := base64.RawURLEncoding
	return strings.Join([]string{hashPrefix, enc.EncodeToString(salt), enc.EncodeToString(derive(password, salt))}, "."), nil
}

type passwordHash struct{ salt, key []byte }

func parseHash(s string) (passwordHash, error) {
	bad := errors.New("ADMIN_PASSWORD_HASH is not valid; create one with `make setup`")
	parts := strings.Split(s, ".")
	if len(parts) != 3 || parts[0] != hashPrefix {
		return passwordHash{}, bad
	}
	salt, err1 := base64.RawURLEncoding.DecodeString(parts[1])
	key, err2 := base64.RawURLEncoding.DecodeString(parts[2])
	if err1 != nil || err2 != nil || len(salt) != saltLen || len(key) != keyLen {
		return passwordHash{}, bad
	}
	return passwordHash{salt, key}, nil
}

func (h passwordHash) matches(password string) bool {
	if len(password) > maxPasswordLen {
		return false
	}
	return subtle.ConstantTimeCompare(derive(password, h.salt), h.key) == 1
}

func derive(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonLanes, keyLen)
}
