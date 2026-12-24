package migrations

import (
	"encoding/base64"
	"errors"
	"testing"
)

func TestScramVerifierOfAKnownPassword(t *testing.T) {
	t.Parallel()
	salt, err := base64.StdEncoding.DecodeString("W22ZaJ0SNY7soEsUEjb6gQ==")
	if err != nil {
		t.Fatal(err)
	}
	const want = "SCRAM-SHA-256$4096:W22ZaJ0SNY7soEsUEjb6gQ==$WG5d8oPm3OtcPnkdi4Uo7BkeZkBFzpcXkuLmtbsT4qY=:wfPLwcE6nTWhTAmQ7tl2KeoiWGPlZqQxSrmfPwDl2dU="
	got, err := scramVerifier("pencil", salt)
	if err != nil || got != want {
		t.Errorf("scramVerifier = %q, %v; want %q", got, err, want)
	}
}

func TestScramVerifierTakesPrintableASCIIAlone(t *testing.T) {
	t.Parallel()
	salt := make([]byte, scramSaltLen)
	for _, password := range []string{" ", "~", "a b~"} {
		if _, err := scramVerifier(password, salt); err != nil {
			t.Errorf("scramVerifier(%q): %v; want it taken", password, err)
		}
	}
	for _, password := range []string{"a\x1f", "\x7fa", "a\n", "caf\u00e9", "a\u00a0b", "a\xff"} {
		if got, err := scramVerifier(password, salt); !errors.Is(err, errPasswordCharacters) || got != "" {
			t.Errorf("scramVerifier(%q) = %q, %v; want errPasswordCharacters", password, got, err)
		}
	}
}
