package sqlite

import (
	"context"
	"database/sql"
	"encoding/binary"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	sqlitedriver "github.com/ncruces/go-sqlite3/driver"
	"github.com/pkg/errors"

	profilepkg "github.com/usememos/memos/internal/profile"
	"github.com/usememos/memos/store"
)

type DB struct {
	db      *sql.DB
	profile *profilepkg.Profile
}

// NewDB opens a database specified by its database driver name and a
// driver-specific data source name, usually consisting of at least a
// database name and connection information.
func NewDB(profile *profilepkg.Profile) (store.Driver, error) {
	// Ensure a DSN is set before attempting to open the database.
	if profile.DSN == "" {
		return nil, errors.New("dsn required")
	}

	path, err := profilepkg.SQLiteDatabasePath(profile.DSN)
	if err != nil {
		return nil, err
	}
	if err := checkSQLiteFileVersion(path); err != nil {
		return nil, err
	}

	dsn, err := connectionURI(profile.DSN)
	if err != nil {
		return nil, err
	}
	sqliteDB, err := sqlitedriver.Open(dsn, registerFunctions)
	if err != nil {
		return nil, errors.Wrap(err, "open Cat_two SQLite database")
	}
	if path == ":memory:" {
		// This engine has no shared cache. A second connection would see an empty database.
		sqliteDB.SetMaxOpenConns(1)
	}
	return &DB{db: sqliteDB, profile: profile}, nil
}

// connectionURI preserves the distinction between plain paths and SQLite file: URIs.
// On plain paths only driver options apply, so e.g. ?mode=memory cannot redirect writes.
func connectionURI(dsn string) (string, error) {
	isURI := strings.HasPrefix(dsn, "file:")
	if isURI {
		dsn, _, _ = strings.Cut(dsn, "#")
	}
	base, raw, _ := strings.Cut(dsn, "?")
	options, err := url.ParseQuery(raw)
	if err != nil {
		return "", errors.Wrap(err, "invalid SQLite connection options")
	}
	if !isURI {
		uri := url.URL{Path: filepath.ToSlash(base)}
		base = "file:" + uri.EscapedPath()
	}
	for key := range options {
		if key == "_pragma" || key == "_txlock" || key == "vfs" {
			continue
		}
		if strings.HasPrefix(key, "_") {
			return "", errors.Errorf("unsupported SQLite driver option %q", key)
		}
		if !isURI {
			options.Del(key)
		}
	}
	if !options.Has("_txlock") {
		options.Set("_txlock", "immediate")
	}
	// Keep FULL durability when the schema check later enables WAL.
	options["_pragma"] = append(options["_pragma"], "busy_timeout(10000)", "foreign_keys(0)", "mmap_size(0)", "synchronous(FULL)")
	return base + "?" + options.Encode(), nil
}

func (d *DB) GetDB() *sql.DB {
	return d.db
}

func (d *DB) Close() error {
	return d.db.Close()
}

// checkSQLiteFileVersion rejects legacy files before SQLite has a chance to
// recover their journals or change their persistent journal mode.
func checkSQLiteFileVersion(path string) error {
	if path == ":memory:" {
		return nil
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return requireNoSQLiteJournal(path)
	}
	if err != nil {
		return errors.Wrap(err, "read SQLite database header")
	}
	defer file.Close()

	var header [72]byte
	n, err := io.ReadFull(file, header[:])
	if n == 0 && errors.Is(err, io.EOF) {
		return requireNoSQLiteJournal(path)
	}
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return errors.Wrap(err, "read SQLite database header")
	}
	if n < len(header) || string(header[:16]) != "SQLite format 3\x00" ||
		!store.SupportsSQLiteFileVersion(binary.BigEndian.Uint32(header[60:64])) ||
		binary.BigEndian.Uint32(header[68:72]) != store.SQLiteApplicationID {
		return store.ErrUnsupportedSchema
	}
	return nil
}

func requireNoSQLiteJournal(path string) error {
	for _, suffix := range []string{"-wal", "-journal"} {
		info, err := os.Stat(path + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return errors.Wrap(err, "inspect SQLite journal")
		}
		if info.Size() != 0 {
			return store.ErrUnsupportedSchema
		}
	}
	return nil
}

// GetDatabaseSize returns the database size in bytes, or -1 if unavailable.
func (d *DB) GetDatabaseSize(ctx context.Context) (int64, error) {
	var pageCount, pageSize int64
	if err := d.db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pageCount); err != nil {
		return -1, errors.Wrap(err, "failed to read page_count")
	}
	if err := d.db.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pageSize); err != nil {
		return -1, errors.Wrap(err, "failed to read page_size")
	}
	return pageCount * pageSize, nil
}
