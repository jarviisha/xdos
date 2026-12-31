package auth

import (
	"strings"
	"testing"
)

func TestPasswordRoundTrip(t *testing.T) {
	password := GeneratePassword()
	encoded, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if strings.Contains(encoded, password) {
		t.Fatal("the stored value contains the password itself")
	}
	if !VerifyPassword(encoded, password) {
		t.Error("the right password was refused")
	}
	if VerifyPassword(encoded, password+"x") {
		t.Error("a wrong password was accepted")
	}
}

func TestHashIsSalted(t *testing.T) {
	password := GeneratePassword()
	first, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	second, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if first == second {
		t.Error("the same password hashed to the same value twice, so the table reveals who shares a password")
	}
	if !VerifyPassword(second, password) {
		t.Error("the second hash does not verify")
	}
}

func TestHashCarriesItsParameters(t *testing.T) {
	encoded, err := HashPassword(GeneratePassword())
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 {
		t.Fatalf("stored value has %d fields: %s", len(parts), encoded)
	}
	if parts[0] != hashScheme {
		t.Errorf("scheme %q", parts[0])
	}
	if parts[1] == "" {
		t.Error("the cost is not stored, so raising it would invalidate every existing hash")
	}
}

func TestHashRejectsShortPassword(t *testing.T) {
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("accepted a five-character password")
	}
}

func TestVerifyRefusesUnreadableStoredValues(t *testing.T) {
	for _, encoded := range []string{
		"",
		"plaintext",
		"pbkdf2_sha256$600000$onlythreefields",
		"bcrypt$12$c2FsdA$aGFzaA",
		"pbkdf2_sha256$zero$c2FsdA$aGFzaA",
		"pbkdf2_sha256$600000$!!!$aGFzaA",
		"pbkdf2_sha256$600000$c2FsdA$!!!",
		"pbkdf2_sha256$0$c2FsdA$aGFzaA",
	} {
		if VerifyPassword(encoded, "anything") {
			t.Errorf("accepted %q as a valid stored password", encoded)
		}
	}
}
