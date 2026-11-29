package fileserver

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/usememos/memos/core/memoexport"
	"github.com/usememos/memos/internal/httphandler"
	"github.com/usememos/memos/internal/identifier"
	"github.com/usememos/memos/internal/ratelimit"
	"github.com/usememos/memos/store"
)

// memoExportRoute downloads one user's Memos export file. The identifier is
// the username, as for avatars.
const memoExportRoute = "/file/users/{identifier}/export"

// Bound both the number of SQL parameters and the download URL length.
const maxSelectedExportMemos = 100

// MemoExporter writes one user's Memos export file. The API service
// implements it; the file server owns the HTTP side of an export so the
// archive streams to the client instead of being held in memory.
type MemoExporter interface {
	CheckMemoExportCapacity(ctx context.Context, user *store.User, memoUIDs ...string) error
	WriteMemoExport(ctx context.Context, user *store.User, w io.Writer, exportTime time.Time, memoUIDs ...string) error
}

// serveMemoExport streams the authenticated user's own Memos export file.
// Only one export runs at a time. HEAD runs every check and answers with the
// headers alone so the client can check availability before downloading.
func (s *FileServerService) serveMemoExport(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	if s.MemoExporter == nil {
		return &httphandler.Error{Code: http.StatusNotFound, Message: http.StatusText(http.StatusNotFound)}
	}
	setSecurityHeaders(w)
	w.Header().Set("Cache-Control", privateAttachmentCacheControl)

	caller, err := s.getCurrentUser(ctx, r)
	if err != nil {
		return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to get current user", Cause: err}
	}
	if caller == nil {
		return &httphandler.Error{Code: http.StatusUnauthorized, Message: "unauthorized access"}
	}
	if r.PathValue("identifier") != caller.Username {
		return &httphandler.Error{Code: http.StatusForbidden, Message: "forbidden access"}
	}

	selectedMemos, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(selectedMemos["memo"]) > maxSelectedExportMemos {
		return &httphandler.Error{Code: http.StatusBadRequest, Message: "invalid memo selection"}
	}
	memoUIDs := slices.Compact(slices.Sorted(slices.Values(selectedMemos["memo"])))
	for _, uid := range memoUIDs {
		if !identifier.UIDMatcher.MatchString(uid) {
			return &httphandler.Error{Code: http.StatusBadRequest, Message: "invalid memo selection"}
		}
	}

	preflight := r.Method == http.MethodHead
	if err := s.admitMemoExport(w, caller, preflight); err != nil {
		return err
	}
	if !preflight {
		defer s.memoExportSemaphore.Release(1)
	}

	if len(memoUIDs) > 0 {
		memos, err := s.Store.ListMemos(ctx, &store.FindMemo{CreatorID: &caller.ID, UIDList: memoUIDs, ExcludeContent: true})
		if err != nil {
			return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to check selected memos", Cause: err}
		}
		if len(memos) != len(memoUIDs) {
			return &httphandler.Error{Code: http.StatusNotFound, Message: "some selected memos are unavailable"}
		}
	}

	exportTime := time.Now().UTC().Truncate(time.Second)
	w.Header().Set("Content-Type", memoexport.MediaType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": memoExportFilename(caller.Username, exportTime)}))
	if preflight {
		if err := s.MemoExporter.CheckMemoExportCapacity(ctx, caller, memoUIDs...); err != nil {
			return memoExportError(err)
		}
		w.WriteHeader(http.StatusOK)
		return nil
	}

	body := &commitOnWrite{ResponseWriter: w, controller: http.NewResponseController(w)}
	if err := s.MemoExporter.WriteMemoExport(ctx, caller, body, exportTime, memoUIDs...); err != nil {
		// Before the first byte this becomes a JSON 500, which the handler
		// wrapper logs and strips the archive headers from. After it, the
		// response is already committed and the client receives a truncated
		// archive, which the wrapper leaves alone, so that case is logged here.
		if body.committed && ctx.Err() == nil {
			slog.Error("memo export failed", slog.Int("user", int(caller.ID)), slog.Any("error", err))
		}
		return memoExportError(err)
	}
	return nil
}

func memoExportError(err error) error {
	if errors.Is(err, memoexport.ErrCapacity) {
		return &httphandler.Error{Code: http.StatusRequestEntityTooLarge, Message: err.Error()}
	}
	return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to export memos", Cause: err}
}

// admitMemoExport charges the caller's archive budget and takes the export
// lock. A preflight only looks: it consumes no budget and releases the lock at
// once, so it reports what a GET would meet without doing its work.
func (s *FileServerService) admitMemoExport(w http.ResponseWriter, caller *store.User, preflight bool) error {
	key := strconv.Itoa(int(caller.ID))
	if s.RateLimiter != nil {
		var decision ratelimit.Decision
		if preflight {
			decision = s.RateLimiter.Allowed(ratelimit.ScopeArchiveUser, key, 1)
		} else {
			decision = s.RateLimiter.Consume(ratelimit.ScopeArchiveUser, key, 1)
		}
		if !decision.Allowed {
			w.Header().Set("Retry-After", strconv.Itoa(max(int(math.Ceil(decision.RetryAfter.Seconds())), 1)))
			return &httphandler.Error{Code: http.StatusTooManyRequests, Message: "too many exports, try again later"}
		}
	}
	if !s.memoExportSemaphore.TryAcquire(1) {
		if s.RateLimiter != nil && !preflight {
			s.RateLimiter.Refund(ratelimit.ScopeArchiveUser, key, 1)
		}
		return &httphandler.Error{Code: http.StatusTooManyRequests, Message: "another export is running, try again later"}
	}
	if preflight {
		s.memoExportSemaphore.Release(1)
	}
	return nil
}

// memoExportFilename is memos-export-<username>-<YYYYMMDDTHHMMSSZ>.zip, the
// name the export format document specifies.
func memoExportFilename(username string, exportTime time.Time) string {
	return "memos-export-" + memoexport.SafeFilename(username) + "-" + exportTime.UTC().Format("20060102T150405Z") + ".zip"
}

// commitOnWrite records whether any byte reached the client, so a failure
// can be reported as an error response only while that is still possible.
type commitOnWrite struct {
	http.ResponseWriter
	committed  bool
	controller *http.ResponseController
}

func (c *commitOnWrite) Write(p []byte) (int, error) {
	// Give each bounded write its own timeout. Large exports can keep making
	// progress indefinitely, and time spent preparing the next ZIP entry is free.
	const chunk = 64 << 10
	defer func() { _ = c.controller.SetWriteDeadline(time.Time{}) }()
	var written int
	for len(p) > 0 {
		_ = c.controller.SetWriteDeadline(time.Now().Add(30 * time.Second))
		c.committed = true
		size := min(len(p), chunk)
		n, err := c.ResponseWriter.Write(p[:size])
		written += n
		if err != nil {
			return written, err
		}
		if n != size {
			return written, io.ErrShortWrite
		}
		p = p[n:]
	}
	return written, nil
}
