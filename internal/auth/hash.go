package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	saltLength         = 16
	keyLength          = 32
	argonMemory uint32 = 19456 // KiB, RFC 9106 second recommendation
	argonTime   uint32 = 2
	argonLanes  uint8  = 1
)

// HashPassword hashes a password with argon2id and returns a PHC string.
func HashPassword(password string) (string, error) {
	salt := make([]byte, saltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonLanes, keyLength)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonLanes,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

type hashParams struct {
	memory uint32
	time   uint32
	lanes  uint8
	salt   []byte
	key    []byte
}

func parseHash(encoded string) (hashParams, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return hashParams{}, fmt.Errorf("not an argon2id PHC string")
	}
	if parts[2] != "v="+strconv.Itoa(argon2.Version) {
		return hashParams{}, fmt.Errorf("unsupported argon2id version")
	}
	var p hashParams
	for _, field := range strings.Split(parts[3], ",") {
		name, value, ok := strings.Cut(field, "=")
		if !ok {
			return hashParams{}, fmt.Errorf("malformed argon2id parameters")
		}
		n, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			return hashParams{}, fmt.Errorf("malformed argon2id parameters")
		}
		switch name {
		case "m":
			p.memory = uint32(n)
		case "t":
			p.time = uint32(n)
		case "p":
			if n > 255 {
				return hashParams{}, fmt.Errorf("invalid argon2id parallelism")
			}
			p.lanes = uint8(n)
		default:
			return hashParams{}, fmt.Errorf("unknown argon2id parameter")
		}
	}
	if p.memory < 8 || p.memory > 256*1024 || p.time == 0 || p.time > 10 || p.lanes == 0 || p.lanes > 8 {
		return hashParams{}, fmt.Errorf("argon2id parameters out of range")
	}
	var err error
	if p.salt, err = base64.RawStdEncoding.DecodeString(parts[4]); err != nil || len(p.salt) < 8 || len(p.salt) > 64 {
		return hashParams{}, fmt.Errorf("invalid argon2id salt")
	}
	if p.key, err = base64.RawStdEncoding.DecodeString(parts[5]); err != nil || len(p.key) < 16 || len(p.key) > 64 {
		return hashParams{}, fmt.Errorf("invalid argon2id key")
	}
	return p, nil
}

// verifyHash checks a password against a PHC string in constant time.
func verifyHash(encoded, password string) bool {
	if len(password) > MaxPasswordLength {
		return false
	}
	p, err := parseHash(encoded)
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), p.salt, p.time, p.memory, p.lanes, uint32(len(p.key)))
	return subtle.ConstantTimeCompare(got, p.key) == 1
}

// dummyPasswordHash is verified when a login names no account, so unknown
// usernames spend the same argon2 work as wrong passwords and cannot be
// enumerated by response time.
var dummyPasswordHash = func() string {
	hash, err := HashPassword("headscale-panel dummy password")
	if err != nil {
		panic(err)
	}
	return hash
}()

func randomToken(size int) (string, error) {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Chmod(mode); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
