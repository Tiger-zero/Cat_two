package api

import (
	"errors"
	"io"
	"io/fs"
	"net/http"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	coreuser "github.com/usememos/memos/core/user"
	"github.com/usememos/memos/internal/httphandler"
	"github.com/usememos/memos/server/auth"
)

const homeWallpaperPath = "/internal/home-wallpaper"

func (s *APIService) registerWallpaperRoutes(mux *http.ServeMux, authorizer *Authorizer) {
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		mux.HandleFunc(method+" "+homeWallpaperPath, requireWebSession(authorizer, s.handleWallpaper))
	}
}

func (s *APIService) handleWallpaper(w http.ResponseWriter, r *http.Request) {
	id := auth.GetUserID(r.Context())
	var data coreuser.Wallpaper
	var err error
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		data, err = s.wallpapers.Get(id)
	case http.MethodPut:
		if err := s.imageProcessingSemaphore.Acquire(r.Context(), 1); err != nil {
			writeHTTPStatusError(w, status.FromContextError(err).Err())
			return
		}
		defer s.imageProcessingSemaphore.Release(1)
		b, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, coreuser.MaxWallpaperBytes))
		if readErr != nil {
			if _, ok := errors.AsType[*http.MaxBytesError](readErr); ok {
				http.Error(w, "wallpaper exceeds 10 MiB", http.StatusRequestEntityTooLarge)
			} else {
				writeHTTPStatusError(w, status.Error(codes.InvalidArgument, "could not read the image"))
			}
			return
		}
		data, err = s.wallpapers.Replace(id, b)
	case http.MethodPatch:
		var input struct {
			Opacity *int `json:"opacity"`
		}
		if err := decodeSettingsRequest(w, r, &input); err != nil || input.Opacity == nil || *input.Opacity < 0 || *input.Opacity > 100 {
			writeHTTPStatusError(w, status.Error(codes.InvalidArgument, "opacity must be an integer between 0 and 100"))
			return
		}
		data, err = s.wallpapers.SetOpacity(id, *input.Opacity)
	case http.MethodDelete:
		data, err = s.wallpapers.Reset(id)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	switch {
	case err == nil:
		_ = httphandler.JSON(w, http.StatusOK, data)
	case errors.Is(err, coreuser.ErrInvalidWallpaper):
		writeHTTPStatusError(w, status.Error(codes.InvalidArgument, coreuser.ErrInvalidWallpaper.Error()))
	case errors.Is(err, fs.ErrNotExist):
		writeHTTPStatusError(w, status.Error(codes.NotFound, "no home wallpaper is configured"))
	default:
		writeHTTPStatusError(w, status.Error(codes.Internal, "could not access home wallpaper"))
	}
}
