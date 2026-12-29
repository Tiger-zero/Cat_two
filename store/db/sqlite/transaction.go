package sqlite

import (
	"errors"

	"github.com/ncruces/go-sqlite3"
)

// IsRetryableTransactionError reports whether err is a transient SQLite locking failure.
func (*DB) IsRetryableTransactionError(err error) bool {
	return errors.Is(err, sqlite3.BUSY) || errors.Is(err, sqlite3.LOCKED)
}
