// Package user holds the rules a user's sign-in fields must meet before they
// are stored, whichever path writes them, and its role's API and store forms.
package user

import (
	"unicode/utf8"

	"github.com/pkg/errors"
	"golang.org/x/crypto/bcrypt"

	"github.com/usememos/memos/internal/identifier"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

// NamePrefix starts every user resource name.
const NamePrefix = "users/"

// ValidateUsername reports whether username may be written as a new or
// changed username.
func ValidateUsername(username string) error {
	if !identifier.IsValidUsername(username) {
		return errors.Errorf("invalid username %q", username)
	}
	return nil
}

// ValidatePassword reports whether password may be set as a user's password.
func ValidatePassword(password string) error {
	if utf8.RuneCountInString(password) < 12 || len(password) > 72 {
		return errors.New("password must contain at least 12 characters and be at most 72 UTF-8 bytes")
	}
	return nil
}

// PasswordMatches checks the existing credential; the minimum length applies
// only when setting a password. bcrypt only distinguishes the first 72 bytes.
func PasswordMatches(hash, password string) bool {
	return len(password) <= 72 && bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// RoleToStore converts an API role for the store; anything but ADMIN is a
// regular user.
func RoleToStore(role apipb.User_Role) store.Role {
	if role == apipb.User_ADMIN {
		return store.RoleAdmin
	}
	return store.RoleUser
}

// RoleFromStore converts a stored role for the API.
func RoleFromStore(role store.Role) apipb.User_Role {
	switch role {
	case store.RoleAdmin:
		return apipb.User_ADMIN
	case store.RoleUser:
		return apipb.User_USER
	default:
		return apipb.User_ROLE_UNSPECIFIED
	}
}
