package user

import (
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestValidateUsername(t *testing.T) {
	tests := []struct {
		name      string
		username  string
		wantError bool
	}{
		{
			name:     "lowercase",
			username: "alice",
		},
		{
			name:     "mixed case",
			username: "Alice",
		},
		{
			name:     "hyphenated",
			username: "alice-smith",
		},
		{
			name:     "one character",
			username: "a",
		},
		{
			name:     "maximum length",
			username: "a" + strings.Repeat("b", 35),
		},
		{
			name:      "too long",
			username:  "a" + strings.Repeat("b", 36),
			wantError: true,
		},
		{
			name:     "digit first",
			username: "1alice",
		},
		{
			name:      "hyphen last",
			username:  "alice-",
			wantError: true,
		},
		{
			name:      "empty",
			username:  "",
			wantError: true,
		},
		{
			name:     "numeric",
			username: "123",
		},
		{
			name:      "email",
			username:  "alice@example.com",
			wantError: true,
		},
		{
			name:      "underscore",
			username:  "alice_smith",
			wantError: true,
		},
		{
			name:      "space",
			username:  "alice smith",
			wantError: true,
		},
		{
			name:      "slash",
			username:  "alice/smith",
			wantError: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateUsername(test.username)
			if test.wantError && err == nil {
				t.Fatalf("ValidateUsername(%q) succeeded, want error", test.username)
			}
			if !test.wantError && err != nil {
				t.Fatalf("ValidateUsername(%q) returned error: %v", test.username, err)
			}
		})
	}
}

func TestValidatePassword(t *testing.T) {
	for _, tt := range []struct {
		password string
		valid    bool
	}{
		{"", false}, {"short", false}, {"testing-password", true}, {strings.Repeat("a", 72), true}, {strings.Repeat("a", 73), false},
		{strings.Repeat("猫", 11), false}, {strings.Repeat("猫", 24), true}, {strings.Repeat("猫", 25), false},
	} {
		if (ValidatePassword(tt.password) == nil) != tt.valid {
			t.Errorf("unexpected password policy for %d UTF-8 bytes", len(tt.password))
		}
	}
}

// A previously configured short password can authenticate until its owner replaces it.
func TestExistingPasswordLength(t *testing.T) {
	for _, password := range []string{"short", strings.Repeat("猫", 24)} {
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		if !PasswordMatches(string(hash), password) || PasswordMatches(string(hash), password+"x") {
			t.Fatal("existing password comparison failed")
		}
	}
}
