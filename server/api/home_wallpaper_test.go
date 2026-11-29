package api

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	coreuser "github.com/usememos/memos/core/user"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/server/fileserver"
	"github.com/usememos/memos/store"
)

func TestHomeWallpaperPersistsPrivatelyAcrossReplacementAndRestart(t *testing.T) {
	svc, ctx := newUploadTestService(t)
	owner, err := svc.fetchCurrentUser(ctx)
	require.NoError(t, err)
	token, _, err := auth.GenerateAccessTokenV2(owner.ID, owner.Username, string(owner.Role), string(owner.RowStatus), owner.PasswordHash, []byte(svc.Secret))
	require.NoError(t, err)
	other := createSpaceTestUser(ctx, t, svc, "wallpaper-other", store.RoleUser)
	otherToken, _, err := auth.GenerateAccessTokenV2(other.ID, other.Username, string(other.Role), string(other.RowStatus), other.PasswordHash, []byte(svc.Secret))
	require.NoError(t, err)

	router := func(service *APIService) http.Handler {
		mux := http.NewServeMux()
		mux.Handle("/internal/", service.NewHandler())
		fileserver.NewFileServerService(service.Profile, service.Store, service.Secret).RegisterRoutes(mux, http.NotFoundHandler())
		return mux
	}
	handler := router(svc)
	call := func(method, endpoint, caller string, data []byte) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, endpoint, bytes.NewReader(data))
		if caller != "" {
			req.Header.Set("Authorization", "Bearer "+caller)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	metadata := func(method string, data []byte) coreuser.Wallpaper {
		t.Helper()
		rec := call(method, homeWallpaperPath, token, data)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var wallpaper coreuser.Wallpaper
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &wallpaper))
		return wallpaper
	}
	makeImage := func(r uint8) []byte {
		frame := image.NewRGBA(image.Rect(0, 0, 2, 2))
		frame.SetRGBA(0, 0, color.RGBA{R: r, A: 255})
		var imageBytes bytes.Buffer
		require.NoError(t, png.Encode(&imageBytes, frame))
		return imageBytes.Bytes()
	}
	media := "/file/users/" + owner.Username + "/wallpaper"
	defaults := coreuser.Wallpaper{Opacity: 45}
	require.Equal(t, defaults, metadata(http.MethodGet, nil))
	require.Equal(t, http.StatusUnauthorized, call(http.MethodPut, homeWallpaperPath, "", []byte("anonymous")).Code)
	require.Equal(t, http.StatusNotFound, call(http.MethodGet, media, token, nil).Code)
	image1, image2 := makeImage(1), makeImage(2)
	saved := metadata(http.MethodPut, image1)
	require.NotEmpty(t, saved.Version)
	require.Equal(t, defaults.Opacity, saved.Opacity)
	for _, value := range []string{`{}`, `{"opacity":101}`, `{"opacity":-1}`, `{"opacity":null}`, `{"opacity":0.5}`} {
		require.Equal(t, http.StatusBadRequest, call(http.MethodPatch, homeWallpaperPath, token, []byte(value)).Code)
	}
	require.Equal(t, 0, metadata(http.MethodPatch, []byte(`{"opacity":0}`)).Opacity)
	require.Equal(t, 100, metadata(http.MethodPatch, []byte(`{"opacity":100}`)).Opacity)
	require.Equal(t, http.StatusBadRequest, call(http.MethodPut, homeWallpaperPath, token, image1[:len(image1)/2]).Code)
	require.Equal(t, http.StatusBadRequest, call(http.MethodPut, homeWallpaperPath, token, []byte("<svg/>")).Code)
	require.Equal(t, http.StatusRequestEntityTooLarge, call(http.MethodPut, homeWallpaperPath, token, make([]byte, coreuser.MaxWallpaperBytes+1)).Code)
	require.Equal(t, http.StatusUnauthorized, call(http.MethodGet, media, "", nil).Code)
	require.Equal(t, http.StatusForbidden, call(http.MethodGet, media, otherToken, nil).Code)
	require.Equal(t, image1, call(http.MethodGet, media, token, nil).Body.Bytes())
	replaced := metadata(http.MethodPut, image2)
	require.NotEqual(t, saved.Version, replaced.Version)
	require.Equal(t, 100, replaced.Opacity)

	restarted := NewAPIService(svc.Secret, svc.Profile, svc.Store)
	handler = router(restarted)
	require.Equal(t, replaced, metadata(http.MethodGet, nil))
	rec := call(http.MethodGet, media, token, nil)
	require.Equal(t, "image/png", rec.Header().Get("Content-Type"))
	require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	require.Equal(t, image2, rec.Body.Bytes())
	untouched := call(http.MethodGet, homeWallpaperPath, otherToken, nil)
	require.JSONEq(t, `{"version":"","opacity":45}`, untouched.Body.String())
	require.Equal(t, defaults, metadata(http.MethodDelete, nil))
	require.Equal(t, http.StatusNotFound, call(http.MethodGet, media, token, nil).Code)
	require.Equal(t, http.StatusNotFound, call(http.MethodPatch, homeWallpaperPath, token, []byte(`{"opacity":24}`)).Code)
	entries, err := os.ReadDir(filepath.Join(svc.Profile.Data, "user-wallpapers"))
	require.NoError(t, err)
	require.Empty(t, entries)
	require.Equal(t, 45, metadata(http.MethodPut, image1).Opacity)
}
