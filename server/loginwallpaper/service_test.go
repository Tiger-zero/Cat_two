package loginwallpaper

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
)

func response(s *Service, path string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

func TestRotationRestartAndOfflineFallback(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	on := true
	setting := func(context.Context) (bool, error) { return on, nil }
	worker := New(dir, setting)
	now := time.Now().UTC().Truncate(time.Second)
	require.Equal(t, http.StatusNotFound, response(worker, metadataPath).Code)
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	pictures := []picture{{ID: a, Title: "第一张", Copyright: "摄影师", JPEG: []byte("first")}, {ID: b, Title: "第二张", JPEG: []byte("next")}}
	pulls := 0
	fetch := func(_ context.Context, previous string, recent []string) (*picture, error) {
		if pulls == 0 {
			require.Empty(t, previous)
		} else if pulls == 1 {
			require.Equal(t, a, previous)
			require.Equal(t, []string{a}, recent)
		}
		pulls++
		if pulls > len(pictures) {
			return nil, errors.New("offline")
		}
		return &pictures[pulls-1], nil
	}
	worker.fetch = fetch
	delay, err := worker.refresh(ctx, now)
	require.NoError(t, err)
	require.Equal(t, rotation, delay)
	meta := response(worker, metadataPath)
	require.Equal(t, http.StatusOK, meta.Code)
	var m struct {
		ImageURL      string
		Title         string
		Copyright     string
		NextRefreshAt time.Time
	}
	require.NoError(t, json.Unmarshal(meta.Body.Bytes(), &m))
	require.Equal(t, "第一张", m.Title)
	require.Equal(t, "摄影师", m.Copyright)
	require.Equal(t, now.Add(rotation), m.NextRefreshAt)
	pic := response(worker, m.ImageURL)
	require.Equal(t, "private, no-cache", pic.Header().Get("Cache-Control"))
	require.Equal(t, "image/jpeg", pic.Header().Get("Content-Type"))
	require.Equal(t, "first", pic.Body.String())
	etag := pic.Header().Get("ETag")
	require.NotEmpty(t, etag)
	revalidate := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, m.ImageURL, nil)
		req.Header.Set("If-None-Match", etag)
		rec := httptest.NewRecorder()
		worker.serve(rec, req)
		return rec
	}
	require.Equal(t, http.StatusNotModified, revalidate().Code)
	require.Empty(t, revalidate().Body.Bytes())
	on = false
	require.Equal(t, http.StatusNotFound, revalidate().Code)
	on = true

	worker = New(dir, setting)
	worker.fetch = fetch
	delay, err = worker.refresh(ctx, now.Add(rotation-time.Second))
	require.NoError(t, err)
	require.Equal(t, time.Second, delay)
	require.Equal(t, 1, pulls)
	_, err = worker.refresh(ctx, now.Add(rotation))
	require.NoError(t, err)
	require.Equal(t, 2, pulls)
	require.Contains(t, response(worker, metadataPath).Body.String(), "第二张")
	require.Equal(t, "first", response(worker, m.ImageURL).Body.String(), "metadata requested just before rotation still has its matching JPEG")
	require.Equal(t, http.StatusNotFound, response(worker, imagePath+"?v=../../current.json").Code)

	outage := now.Add(4 * retention)
	_, err = worker.refresh(ctx, outage)
	require.ErrorContains(t, err, "offline")
	require.NoError(t, worker.clean(outage))
	_, err = os.Stat(worker.imageFile(a))
	require.ErrorIs(t, err, os.ErrNotExist)
	// The latest successful image survives a long outage and a cold restart.
	worker = New(dir, setting)
	require.Equal(t, "next", response(worker, imagePath+"?v="+b).Body.String())
	on = false
	worker.fetch = func(context.Context, string, []string) (*picture, error) {
		t.Fatal("fetched while disabled")
		return nil, nil
	}
	_, err = worker.refresh(ctx, outage)
	require.NoError(t, err)
	for _, path := range []string{metadataPath, imagePath + "?v=" + b} {
		w := response(worker, path)
		require.Equal(t, http.StatusNotFound, w.Code)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	}
}

func TestCleanupConfinedToManagedFilesAndFirstFailure(t *testing.T) {
	root := t.TempDir()
	s := New(root, func(context.Context) (bool, error) { return true, nil })
	s.fetch = func(context.Context, string, []string) (*picture, error) { return nil, errors.New("offline") }
	_, err := s.refresh(t.Context(), time.Now())
	require.Error(t, err)
	require.Equal(t, http.StatusNotFound, response(s, metadataPath).Code)
	require.NoError(t, os.MkdirAll(s.dir, 0700))
	for _, file := range []string{"my-upload.jpg", ".partial-crashed", strings.Repeat("c", 64) + ".jpg"} {
		require.NoError(t, os.WriteFile(filepath.Join(s.dir, file), []byte("x"), 0600))
	}
	require.NoError(t, s.clean(time.Now().Add(retention+time.Hour)))
	files, err := os.ReadDir(s.dir)
	require.NoError(t, err)
	require.Len(t, files, 1)
	require.Equal(t, "my-upload.jpg", files[0].Name())
}

func TestWorkerCancelsWhenDisabledAndOnShutdown(t *testing.T) {
	var enabled atomic.Bool
	enabled.Store(true)
	s := New(t.TempDir(), func(context.Context) (bool, error) { return enabled.Load(), nil })
	started := make(chan struct{}, 2)
	stopped := make(chan struct{}, 2)
	s.fetch = func(ctx context.Context, _ string, _ []string) (*picture, error) {
		started <- struct{}{}
		<-ctx.Done()
		stopped <- struct{}{}
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); s.Run(ctx) }()
	await := func(ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(3 * time.Second):
			t.Fatal("wallpaper worker timed out")
		}
	}
	await(started)
	enabled.Store(false)
	s.SetEnabled(false)
	await(stopped)
	enabled.Store(true)
	s.SetEnabled(true)
	await(started)
	cancel()
	await(stopped)
	await(done)
}
