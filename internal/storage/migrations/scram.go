package migrations

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
)

const (
	// scramIterations is Postgres's own default, scram_iterations.
	scramIterations = 4096
	// scramSaltLen is the length in bytes of the salts Postgres makes.
	scramSaltLen = 16
)

// errPasswordCharacters refuses a password scramVerifier cannot serve. It
// never says which character, since that is part of the password.
var errPasswordCharacters = errors.New("the password has a character outside printable ASCII (U+0020 to U+007E)")

// scramVerifier returns what Postgres stores of a password for
// SCRAM-SHA-256 sign-in (RFC 5803). Given to ALTER ROLE as the password, it
// is stored as it is.
//
// The password must be printable ASCII. Postgres and the driver each
// normalise other characters before hashing, by tables that differ, so such
// a password could be stored and then never match at sign-in.
func scramVerifier(password string, salt []byte) (string, error) {
	for i := range len(password) {
		if password[i] < ' ' || password[i] > '~' {
			return "", errPasswordCharacters
		}
	}
	salted, err := pbkdf2.Key(sha256.New, password, salt, scramIterations, sha256.Size)
	if err != nil {
		return "", fmt.Errorf("deriving the key: %w", err)
	}
	storedKey := sha256.Sum256(hmacSHA256(salted, "Client Key"))
	encode := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("SCRAM-SHA-256$%d:%s$%s:%s",
		scramIterations, encode(salt), encode(storedKey[:]), encode(hmacSHA256(salted, "Server Key"))), nil
}

func hmacSHA256(key []byte, message string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(message))
	return mac.Sum(nil)
}
