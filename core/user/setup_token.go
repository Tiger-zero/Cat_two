package user

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	pkgerrors "github.com/pkg/errors"

	"github.com/usememos/memos/store"
)

const SetupTokenFile = "setup-token"

// SetupToken proves access to the instance data directory during the initial
// administrator setup. Only its digest is retained by the HTTP process.
type SetupToken struct {
	path     string
	digest   [sha256.Size]byte
	consumed atomic.Bool
}

func PrepareSetupToken(ctx context.Context, db *store.Store, dataDir string) (*SetupToken, error) {
	users, err := db.ListUsers(ctx, &store.FindUser{Limit: new(1)})
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dataDir, SetupTokenFile)
	if len(users) != 0 {
		// The administrator may have been provisioned from a local configuration.
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("could not remove inactive administrator setup token", "error", err)
		}
		return nil, nil
	}
	var secret [16]byte
	rand.Read(secret[:])
	code := hex.EncodeToString(secret[:])

	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	switch {
	case err == nil:
		info, writeErr := file.Stat()
		if writeErr == nil {
			if info.Mode().Perm()&0o077 != 0 {
				writeErr = pkgerrors.Errorf("data directory must support private permissions for %s", SetupTokenFile)
			} else {
				_, writeErr = file.WriteString(code + "\n")
			}
		}
		if err := errors.Join(writeErr, file.Close()); err != nil {
			_ = os.Remove(path)
			return nil, err
		}
	case errors.Is(err, fs.ErrExist):
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() != int64(len(code)+1) {
			return nil, pkgerrors.Errorf("invalid %s: expected a private setup token file; remove it locally to generate a new token", SetupTokenFile)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		code = strings.TrimSuffix(string(data), "\n")
		decoded, err := hex.DecodeString(code)
		if err != nil || len(decoded) != len(secret) {
			return nil, pkgerrors.Errorf("invalid %s: remove it locally to generate a new token", SetupTokenFile)
		}
	default:
		return nil, err
	}
	return &SetupToken{path: path, digest: sha256.Sum256([]byte(code))}, nil
}

func (s *SetupToken) Matches(code string) bool {
	if s == nil || s.consumed.Load() {
		return false
	}
	hash := sha256.Sum256([]byte(code))
	return subtle.ConstantTimeCompare(s.digest[:], hash[:]) == 1
}

func (s *SetupToken) Consume() error {
	s.consumed.Store(true)
	return os.Remove(s.path)
}
