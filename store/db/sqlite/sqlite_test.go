package sqlite

import (
	"net/url"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/internal/profile"
)

func TestSQLitePooledConnections(t *testing.T) {
	ctx := t.Context()
	for _, kind := range []string{"path", "uri"} {
		t.Run(kind, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "笔记 #100%.db")
			// Only a file: URI may opt in to an in-memory database.
			dsn := file + "?mode=memory"
			if kind == "uri" {
				dsn = "file:" + (&url.URL{Path: filepath.ToSlash(file)}).EscapedPath() + "?mode=rwc#label"
			}
			store, err := NewDB(&profile.Profile{DSN: dsn})
			require.NoError(t, err)
			defer store.Close()
			db := store.GetDB()
			_, err = db.ExecContext(ctx, "PRAGMA journal_mode=WAL")
			require.NoError(t, err)
			require.FileExists(t, file)

			// Keep both connections checked out so the pool must initialize a second one.
			for range 2 {
				conn, err := db.Conn(ctx)
				require.NoError(t, err)
				defer conn.Close()
				var folded string
				var matched, timeout, foreignKeys, synchronous int
				err = conn.QueryRowContext(ctx, `SELECT memos_unicode_lower('Straße'), '标签42' REGEXP '^标签\d+$',
					(SELECT timeout FROM pragma_busy_timeout), (SELECT foreign_keys FROM pragma_foreign_keys),
					(SELECT synchronous FROM pragma_synchronous)`).Scan(&folded, &matched, &timeout, &foreignKeys, &synchronous)
				require.NoError(t, err)
				require.Equal(t, "strasse", folded)
				require.Equal(t, 1, matched)
				require.Equal(t, 10000, timeout)
				require.Zero(t, foreignKeys)
				require.Equal(t, 2, synchronous)
			}
		})
	}
}

func TestSQLiteRejectsUnsupportedDriverOptions(t *testing.T) {
	// Silently dropping this legacy option could open a read-only database for writes.
	file := filepath.Join(t.TempDir(), "notes.db")
	_, err := NewDB(&profile.Profile{DSN: file + "?_query_only=1"})
	require.ErrorContains(t, err, "unsupported SQLite driver option")
	require.NoFileExists(t, file)
}

func TestSQLiteInMemoryConnection(t *testing.T) {
	for _, dsn := range []string{":memory:", "file:unit?mode=memory&cache=shared"} {
		t.Run(dsn, func(t *testing.T) {
			store, err := NewDB(&profile.Profile{DSN: dsn})
			require.NoError(t, err)
			defer store.Close()
			db := store.GetDB()
			require.Equal(t, 1, db.Stats().MaxOpenConnections)
			var file string
			require.NoError(t, db.QueryRowContext(t.Context(), "SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&file))
			require.Empty(t, file)
		})
	}
}
