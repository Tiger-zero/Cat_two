// Package loginwallpaper maintains the public Bing background for the sign-in page.
package loginwallpaper

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/internal/httphandler"
)

const (
	metadataPath = "/auth/wallpaper"
	imagePath    = metadataPath + "/image"
	rotation     = 8 * time.Hour
	retention    = 3 * 24 * time.Hour
	retryAfter   = 5 * time.Minute
)

var validID = regexp.MustCompile(`^[a-f0-9]{64}$`)

type picture struct {
	ID, Title, Copyright string
	JPEG                 []byte
}

type entry struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Copyright  string    `json:"copyright"`
	SelectedAt time.Time `json:"selectedAt"`
	// Recent lists the last archive selections, most recent first.
	Recent []string `json:"recent"`
}

// Service owns a single background worker. Public requests only read local files.
type Service struct {
	dir     string
	enabled func(context.Context) (bool, error)
	fetch   func(context.Context, string, []string) (*picture, error)
	current atomic.Pointer[entry]
	wake    chan struct{}
	mu      sync.Mutex
	cancel  context.CancelFunc
}

// New restores the current picture from the instance's dedicated login cache.
func New(dataDir string, enabled func(context.Context) (bool, error)) *Service {
	s := &Service{dir: filepath.Join(dataDir, "cache", "login-wallpaper"), enabled: enabled, wake: make(chan struct{}, 1)}
	client := newBingClient()
	s.fetch = func(ctx context.Context, previous string, recent []string) (*picture, error) {
		return fetchBing(ctx, client, previous, recent)
	}
	file, err := os.OpenInRoot(s.dir, "current.json")
	if err != nil {
		return s
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, (256<<10)+1))
	var item entry
	if err == nil && len(raw) <= (256<<10) && json.Unmarshal(raw, &item) == nil && validID.MatchString(item.ID) && !item.SelectedAt.IsZero() {
		if file, err := os.Stat(s.imageFile(item.ID)); err == nil && file.Mode().IsRegular() && file.Size() > 0 && file.Size() <= maxImageBytes {
			s.current.Store(&item)
		}
	}
	return s
}

// SetEnabled wakes the worker after a settings change and cancels an in-flight download when disabled.
func (s *Service) SetEnabled(enabled bool) {
	if !enabled {
		s.mu.Lock()
		if s.cancel != nil {
			s.cancel()
		}
		s.mu.Unlock()
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run rotates independently of visits, stops on cancellation, and preserves the last successful image when offline.
func (s *Service) Run(ctx context.Context) {
	nextCleanup := time.Time{}
	for ctx.Err() == nil {
		now := time.Now().UTC()
		if !now.Before(nextCleanup) {
			if err := s.clean(now); err != nil {
				slog.Warn("failed to clean login wallpaper cache", "error", err)
			}
			nextCleanup = now.Add(retention)
		}
		fetchCtx, cancel := context.WithCancel(ctx)
		s.mu.Lock()
		s.cancel = cancel
		s.mu.Unlock()
		delay, err := s.refresh(fetchCtx, now)
		if err != nil && fetchCtx.Err() == nil {
			slog.Warn("login wallpaper refresh postponed", "error", err)
		}
		cancel()
		s.mu.Lock()
		s.cancel = nil
		s.mu.Unlock()
		timer := time.NewTimer(min(delay, time.Until(nextCleanup)))
		select {
		case <-ctx.Done():
		case <-s.wake:
		case <-timer.C:
		}
		timer.Stop()
	}
}

func (s *Service) refresh(ctx context.Context, now time.Time) (time.Duration, error) {
	enabled, err := s.enabled(ctx)
	if err != nil {
		return retryAfter, err
	}
	if !enabled {
		return retention, nil
	}
	var previous string
	var recent []string
	if current := s.current.Load(); current != nil {
		delay := current.SelectedAt.Add(rotation).Sub(now)
		if delay > 0 {
			return min(delay, rotation), nil
		}
		previous, recent = current.ID, current.Recent
	}
	img, err := s.fetch(ctx, previous, recent)
	if err != nil {
		return retryAfter, err
	}
	if err := ctx.Err(); err != nil {
		return retryAfter, err
	}
	next := &entry{ID: img.ID, Title: img.Title, Copyright: img.Copyright, SelectedAt: now, Recent: []string{img.ID}}
	for _, id := range recent {
		if id != img.ID && len(next.Recent) < archiveSize {
			next.Recent = append(next.Recent, id)
		}
	}
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		return retryAfter, err
	}
	if err := s.writeFile(img.ID+".jpg", img.JPEG); err != nil {
		return retryAfter, err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return retryAfter, err
	}
	if err := s.writeFile("current.json", raw); err != nil {
		return retryAfter, err
	}
	s.current.Store(next)
	// A former offline fallback may already be beyond retention when replaced.
	if err := s.clean(now); err != nil {
		slog.Warn("failed to clean login wallpaper cache", "error", err)
	}
	return rotation, nil
}

func (s *Service) imageFile(id string) string { return filepath.Join(s.dir, id+".jpg") }

// Replace within the same directory so readers and restarts never see a partially written image or index.
func (s *Service) writeFile(name string, data []byte) error {
	f, err := os.CreateTemp(s.dir, ".partial-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(s.dir, name))
}

func (s *Service) clean(now time.Time) error {
	list, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	current := s.current.Load()
	for _, file := range list {
		name := file.Name()
		id, jpg := strings.CutSuffix(name, ".jpg")
		if current != nil && jpg && current.ID == id {
			continue
		}
		isCachedImage := jpg && validID.MatchString(id)
		if !isCachedImage && !strings.HasPrefix(name, ".partial-") {
			continue
		}
		info, err := file.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() && !info.ModTime().After(now.Add(-retention)) {
			if err := os.Remove(filepath.Join(s.dir, name)); err != nil {
				return err
			}
		}
	}
	return nil
}

// RegisterRoutes exposes metadata and the matching cached JPEG from the application's origin.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	handler := httphandler.GET(http.HandlerFunc(s.serve), nil)
	mux.Handle(metadataPath, handler)
	mux.Handle(imagePath, handler)
}

func (s *Service) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	current := s.current.Load()
	enabled, err := s.enabled(r.Context())
	if err != nil || !enabled || current == nil {
		httphandler.NotFound(w, r)
		return
	}
	if r.URL.Path == metadataPath {
		_ = httphandler.JSON(w, http.StatusOK, struct {
			ImageURL      string    `json:"imageUrl"`
			Title         string    `json:"title"`
			Copyright     string    `json:"copyright"`
			NextRefreshAt time.Time `json:"nextRefreshAt"`
		}{imagePath + "?v=" + current.ID, current.Title, current.Copyright, current.SelectedAt.Add(rotation)})
		return
	}
	id := r.URL.Query().Get("v")
	// Pin image bytes to the metadata even if a rotation happens between the two requests.
	if !validID.MatchString(id) || (id != current.ID && !slices.Contains(current.Recent, id)) {
		httphandler.NotFound(w, r)
		return
	}
	file, err := os.OpenInRoot(s.dir, id+".jpg")
	if err != nil {
		httphandler.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxImageBytes {
		httphandler.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", fmt.Sprintf(`W/"%s-%x-%x"`, id, info.ModTime().UnixNano(), info.Size()))
	http.ServeContent(w, r, "wallpaper.jpg", info.ModTime(), file)
}
