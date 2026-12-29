package sqlite

import (
	"errors"
	"regexp"
	"sync"
	"sync/atomic"

	"github.com/ncruces/go-sqlite3"
	"golang.org/x/text/cases"
)

var unicodeFold = cases.Fold()

// registerFunctions installs the search operators on every pooled connection.
func registerFunctions(conn *sqlite3.Conn) error {
	if err := conn.CreateFunction("memos_unicode_lower", 1, sqlite3.DETERMINISTIC, unicodeLower); err != nil {
		return err
	}
	return conn.CreateFunction("regexp", 2, sqlite3.DETERMINISTIC, regexpMatch)
}

func unicodeLower(ctx sqlite3.Context, args ...sqlite3.Value) {
	switch args[0].Type() {
	case sqlite3.TEXT, sqlite3.BLOB:
		ctx.ResultText(unicodeFold.String(args[0].Text()))
	default:
		ctx.ResultValue(args[0])
	}
}

func regexpMatch(ctx sqlite3.Context, args ...sqlite3.Value) {
	if args[0].Type() == sqlite3.NULL || args[1].Type() == sqlite3.NULL {
		ctx.ResultBool(false)
		return
	}
	if args[0].Type() != sqlite3.TEXT {
		ctx.ResultError(errors.New("regexp pattern must be a string"))
		return
	}
	if kind := args[1].Type(); kind != sqlite3.TEXT && kind != sqlite3.BLOB {
		ctx.ResultBool(false)
		return
	}
	re, err := compileRegexp(args[0].Text())
	if err != nil {
		ctx.ResultError(err)
		return
	}
	ctx.ResultBool(re.MatchString(args[1].Text()))
}

var (
	// regexpCache memoizes compiled patterns; keys are pattern strings.
	regexpCache sync.Map
	// regexpCacheSize counts cached patterns so a stream of distinct
	// attacker-chosen patterns cannot grow the cache without bound.
	regexpCacheSize atomic.Int64
)

// maxRegexpCacheEntries caps the compiled-pattern cache. When it is full the
// cache is cleared rather than evicted entry by entry; recompiling a pattern
// is cheap next to letting the cache grow unbounded.
const maxRegexpCacheEntries = 256

// compileRegexp compiles and caches a RE2 pattern.
func compileRegexp(pattern string) (*regexp.Regexp, error) {
	if cached, ok := regexpCache.Load(pattern); ok {
		if re, ok := cached.(*regexp.Regexp); ok {
			return re, nil
		}
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	if regexpCacheSize.Load() >= maxRegexpCacheEntries {
		regexpCache.Clear()
		regexpCacheSize.Store(0)
	}
	if _, loaded := regexpCache.LoadOrStore(pattern, re); !loaded {
		regexpCacheSize.Add(1)
	}
	return re, nil
}
