package fileserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/disintegration/imaging"
	"github.com/pkg/errors"
	"golang.org/x/sync/semaphore"

	"github.com/usememos/memos/core/access"
	coreuser "github.com/usememos/memos/core/user"
	"github.com/usememos/memos/internal/httphandler"
	"github.com/usememos/memos/internal/identifier"
	"github.com/usememos/memos/internal/imagelimit"
	"github.com/usememos/memos/internal/motionphoto"
	"github.com/usememos/memos/internal/profile"
	"github.com/usememos/memos/internal/ratelimit"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

// Constants for file serving configuration.
const (
	// thumbnailCacheFolder is the folder name where thumbnail images are stored.
	thumbnailCacheFolder = ".thumbnail_cache"

	// motionCacheFolder is the folder name where extracted motion clips are stored.
	motionCacheFolder = ".motion_cache"

	// thumbnailMaxSize is the maximum dimension (width or height) for thumbnails.
	thumbnailMaxSize = 600

	// thumbnailMetadataProbeSize is the maximum number of original image bytes inspected
	// before thumbnail generation to detect metadata that the JPEG thumbnail pipeline cannot preserve.
	thumbnailMetadataProbeSize = 1 << 20

	// maxConcurrentThumbnails limits concurrent thumbnail generation to prevent memory exhaustion.
	maxConcurrentThumbnails = 3

	// thumbnailFailedMarkerSuffix names the empty file left next to a
	// thumbnail that could not be generated, so an image that fails to decode
	// is not decoded again on every request.
	thumbnailFailedMarkerSuffix = ".failed"

	// cacheMaxAge is the max-age value for Cache-Control headers (1 hour).
	cacheMaxAge = "public, max-age=3600"

	privateAttachmentCacheControl = "private, no-store"
)

// xssUnsafeTypes contains MIME types that could execute scripts if served directly.
// These are served as application/octet-stream to prevent XSS attacks.
var xssUnsafeTypes = map[string]bool{
	"text/html":                true,
	"text/javascript":          true,
	"application/javascript":   true,
	"application/x-javascript": true,
	"text/xml":                 true,
	"application/xml":          true,
	"application/xhtml+xml":    true,
}

// thumbnailSupportedTypes contains image MIME types that support thumbnail generation.
var thumbnailSupportedTypes = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/jpg":  true,
	"image/heic": true,
	"image/heif": true,
	"image/webp": true,
}

// avatarAllowedTypes contains MIME types allowed for user avatars.
var avatarAllowedTypes = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/jpg":  true,
	"image/gif":  true,
	"image/webp": true,
	"image/heic": true,
	"image/heif": true,
}

var errUseOriginalForThumbnail = errors.New("serve original image instead of metadata-stripping thumbnail")

// errThumbnailUnsupported marks an image the server will never thumbnail:
// one whose declared size exceeds the decode bound or whose bytes do not
// decode. Only these failures are remembered; a storage read error is
// transient and must be retried.
var errThumbnailUnsupported = errors.New("image cannot be thumbnailed")

// dataURIRegex parses data URI format: data:image/png;base64,iVBORw0KGgo...
var dataURIRegex = regexp.MustCompile(`^data:(?P<type>[^;]+);base64,(?P<base64>.+)`)

// FileServerService handles HTTP file serving with proper range request support.
type FileServerService struct {
	Profile       *profile.Profile
	Store         *store.Store
	authenticator *auth.Authenticator

	// MemoExporter writes memo export archives; nil disables the export route.
	MemoExporter MemoExporter
	// RateLimiter bounds export requests; nil disables the limit.
	RateLimiter ratelimit.Limiter

	// thumbnailSemaphore limits concurrent thumbnail generation.
	thumbnailSemaphore *semaphore.Weighted
	// memoExportSemaphore admits one export at a time.
	memoExportSemaphore *semaphore.Weighted
}

// NewFileServerService creates a new file server service.
func NewFileServerService(profile *profile.Profile, store *store.Store, secret string) *FileServerService {
	return &FileServerService{
		Profile:             profile,
		Store:               store,
		authenticator:       auth.NewAuthenticator(store, secret),
		thumbnailSemaphore:  semaphore.NewWeighted(maxConcurrentThumbnails),
		memoExportSemaphore: semaphore.NewWeighted(1),
	}
}

// RegisterRoutes registers HTTP file serving routes.
func (s *FileServerService) RegisterRoutes(mux *http.ServeMux, fallback http.Handler) {
	mux.Handle("/file/attachments/{uid}", httphandler.GET(httphandler.Func(s.serveAttachmentFile), fallback))
	mux.Handle("/file/attachments/{uid}/{filename}", httphandler.GET(httphandler.Func(s.serveAttachmentFile), fallback))
	mux.Handle("GET /file/users/{identifier}/wallpaper", httphandler.Func(s.serveWallpaper))
	mux.Handle("/file/users/{identifier}/avatar", httphandler.GET(httphandler.Func(s.serveUserAvatar), fallback))
	// A method pattern so that HEAD is served too: the web client sends a HEAD
	// preflight before it hands the download to the browser.
	mux.Handle("GET "+memoExportRoute, httphandler.Func(s.serveMemoExport))
}

// =============================================================================
// HTTP Handlers
// =============================================================================

// serveAttachmentFile serves attachment binary content using native HTTP.
func (s *FileServerService) serveAttachmentFile(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	w.Header().Set("Cache-Control", privateAttachmentCacheControl)
	user, err := s.getCurrentUser(ctx, r)
	if err != nil {
		return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to get current user", Cause: err}
	}
	if !access.IsActiveUser(user) {
		return &httphandler.Error{Code: http.StatusUnauthorized, Message: "unauthorized access"}
	}

	uid := r.PathValue("uid")
	if !identifier.UIDMatcher.MatchString(uid) {
		return &httphandler.Error{Code: http.StatusNotFound, Message: "attachment not found"}
	}
	wantThumbnail := r.URL.Query().Get("thumbnail") == "true"
	wantMotion := r.URL.Query().Get("motion") == "true"

	// Authorize the attachment before opening a file or serving a derivative.
	attachment, err := s.Store.GetAttachment(ctx, &store.FindAttachment{UID: &uid})
	if err != nil {
		return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to get attachment", Cause: err}
	}
	if attachment == nil {
		return &httphandler.Error{Code: http.StatusNotFound, Message: "attachment not found"}
	}

	if err := s.checkAttachmentPermission(ctx, user, attachment); err != nil {
		return err
	}
	// External attachments carry no blob; their reference is the upstream URL
	// the content lives at, so they are answered with a redirect.
	if attachment.StorageType == storepb.AttachmentStorageType_EXTERNAL {
		return serveExternalAttachment(w, r, attachment)
	}
	if attachment.StorageType != storepb.AttachmentStorageType_LOCAL {
		return &httphandler.Error{Code: http.StatusNotFound, Message: "attachment file not found"}
	}

	if wantMotion {
		return s.serveMotionClip(w, r, attachment)
	}

	return s.serveAttachmentContent(w, r, attachment, wantThumbnail)
}

// serveWallpaper uses the same cookie or bearer authentication as private
// attachments. The URL cannot select a different account's file.
func (s *FileServerService) serveWallpaper(w http.ResponseWriter, r *http.Request) error {
	setSecurityHeaders(w)
	w.Header().Set("Cache-Control", privateAttachmentCacheControl)
	caller, err := s.getCurrentUser(r.Context(), r)
	if err != nil {
		return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to get current user", Cause: err}
	}
	if !access.IsActiveUser(caller) {
		return &httphandler.Error{Code: http.StatusUnauthorized, Message: "authentication required"}
	}
	if caller.Username != r.PathValue("identifier") {
		return &httphandler.Error{Code: http.StatusForbidden, Message: "forbidden access"}
	}
	file, err := coreuser.OpenWallpaper(s.Profile.Data, caller.ID)
	if errors.Is(err, fs.ErrNotExist) {
		return &httphandler.Error{Code: http.StatusNotFound, Message: "wallpaper not found"}
	}
	if err != nil {
		return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to open wallpaper", Cause: err}
	}
	defer file.Close()
	// ServeContent sniffs the actual image type from the validated bytes.
	http.ServeContent(w, r, "", time.Time{}, file)
	return nil
}

// serveUserAvatar serves user avatar images.
func (s *FileServerService) serveUserAvatar(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()

	allowAnonymous, err := s.Store.AllowsAnonymousAccess(ctx)
	if err != nil {
		return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to get instance access policy", Cause: err}
	}
	cacheControl := cacheMaxAge
	// On a private instance, avatars are not exposed to anonymous visitors; a
	// valid session, access token, or PAT is required.
	if !allowAnonymous {
		cacheControl = privateAttachmentCacheControl
		viewer, err := s.getCurrentUser(ctx, r)
		if err != nil {
			return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to get current user", Cause: err}
		}
		if viewer == nil {
			return &httphandler.Error{Code: http.StatusUnauthorized, Message: "unauthorized access"}
		}
	}

	identifier := r.PathValue("identifier")

	user, err := s.Store.GetUser(ctx, &store.FindUser{Username: &identifier})
	if err != nil {
		return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to get user", Cause: err}
	}
	if user == nil {
		return &httphandler.Error{Code: http.StatusNotFound, Message: "user not found"}
	}
	if user.AvatarURL == "" {
		return &httphandler.Error{Code: http.StatusNotFound, Message: "avatar not found"}
	}

	imageType, imageData, err := parseDataURI(user.AvatarURL)
	if err != nil {
		return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to parse avatar data", Cause: err}
	}

	if !avatarAllowedTypes[imageType] {
		return &httphandler.Error{Code: http.StatusBadRequest, Message: "invalid avatar image type"}
	}

	setSecurityHeaders(w)
	w.Header().Set("Cache-Control", cacheControl)

	return httphandler.Blob(w, http.StatusOK, imageType, imageData)
}

// =============================================================================
// File Serving Methods
// =============================================================================

// serveExternalAttachment redirects the client to an external attachment's
// recorded URL. External rows carry no blob, so there is nothing to stream or
// thumbnail locally; only http(s) targets are redirected so a malformed or
// hostile reference cannot turn the file route into an open redirector for
// other schemes.
func serveExternalAttachment(w http.ResponseWriter, r *http.Request, attachment *store.Attachment) error {
	target, err := url.Parse(attachment.Reference)
	if err != nil || target.Hostname() == "" || (target.Scheme != "http" && target.Scheme != "https") {
		return &httphandler.Error{Code: http.StatusInternalServerError, Message: "attachment has no servable external URL"}
	}
	setSecurityHeaders(w)
	http.Redirect(w, r, attachment.Reference, http.StatusFound)
	return nil
}

// serveAttachmentContent serves a local attachment or its generated thumbnail.
func (s *FileServerService) serveAttachmentContent(w http.ResponseWriter, r *http.Request, attachment *store.Attachment, wantThumbnail bool) error {
	// Generate thumbnail for supported image types.
	if wantThumbnail && thumbnailSupportedTypes[attachment.Type] {
		if thumbnailBlob, err := s.getOrGenerateThumbnail(r.Context(), attachment); err != nil {
			if !errors.Is(err, errUseOriginalForThumbnail) {
				slog.Warn("failed to get thumbnail", "error", err)
			}
		} else {
			setSecurityHeaders(w)
			setMediaHeaders(w, "image/jpeg", attachment.Type)
			return httphandler.Blob(w, http.StatusOK, "image/jpeg", thumbnailBlob)
		}
	}

	contentType := sanitizeContentType(attachment.Type)
	setSecurityHeaders(w)
	setMediaHeaders(w, contentType, attachment.Type)

	// Force download for non-media files to prevent XSS execution.
	if !isMediaType(attachment.Type) && !strings.HasPrefix(contentType, "image/") && contentType != "application/pdf" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": attachment.Filename}))
	}

	return s.serveLocalFile(w, r, attachment)
}

// =============================================================================
// Storage Operations
// =============================================================================

// resolveLocalPath converts a storage reference to an absolute file path.
func (s *FileServerService) resolveLocalPath(reference string) string {
	filePath := filepath.FromSlash(reference)
	if !filepath.IsAbs(filePath) {
		filePath = filepath.Join(s.Profile.Data, filePath)
	}
	return filePath
}

// serveLocalFile serves an attachment stored on disk. A file that is gone
// answers with the JSON error envelope like every other storage failure,
// instead of the plain-text page net/http would write for it.
func (s *FileServerService) serveLocalFile(w http.ResponseWriter, r *http.Request, attachment *store.Attachment) error {
	path := s.resolveLocalPath(attachment.Reference)
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &httphandler.Error{Code: http.StatusNotFound, Message: "attachment file not found", Cause: err}
		}
		return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to read attachment file", Cause: err}
	}
	if info.IsDir() {
		return &httphandler.Error{Code: http.StatusNotFound, Message: "attachment file not found"}
	}
	http.ServeFile(w, r, path)
	return nil
}

// =============================================================================
// Thumbnail Generation
// =============================================================================

// getOrGenerateThumbnail returns the thumbnail image of the attachment.
// Uses semaphore to limit concurrent thumbnail generation and prevent memory exhaustion.
func (s *FileServerService) getOrGenerateThumbnail(ctx context.Context, attachment *store.Attachment) ([]byte, error) {
	thumbnailPath, err := s.getThumbnailPath(attachment)
	if err != nil {
		return nil, err
	}

	// Fast path: return cached thumbnail if exists.
	if blob, err := os.ReadFile(thumbnailPath); err == nil {
		return blob, nil
	}
	if _, err := os.Stat(thumbnailPath + thumbnailFailedMarkerSuffix); err == nil {
		return nil, errUseOriginalForThumbnail
	}

	useOriginal, err := s.shouldUseOriginalForThumbnail(attachment)
	if err != nil {
		return nil, err
	}
	if useOriginal {
		return nil, errUseOriginalForThumbnail
	}

	// Acquire semaphore to limit concurrent generation.
	if err := s.thumbnailSemaphore.Acquire(ctx, 1); err != nil {
		return nil, errors.Wrap(err, "failed to acquire semaphore")
	}
	defer s.thumbnailSemaphore.Release(1)

	// Double-check after acquiring semaphore (another goroutine may have generated it).
	if blob, err := os.ReadFile(thumbnailPath); err == nil {
		return blob, nil
	}
	if _, err := os.Stat(thumbnailPath + thumbnailFailedMarkerSuffix); err == nil {
		return nil, errUseOriginalForThumbnail
	}

	blob, err := s.generateThumbnail(attachment, thumbnailPath)
	if errors.Is(err, errThumbnailUnsupported) && ctx.Err() == nil {
		// Remember the verdict so the next request serves the original
		// without decoding again. A canceled request is not a verdict on the
		// image. The marker is removed with the attachment's other derived
		// caches.
		if markerErr := os.WriteFile(thumbnailPath+thumbnailFailedMarkerSuffix, nil, 0644); markerErr != nil {
			slog.Warn("failed to record thumbnail failure", "error", markerErr)
		}
	}
	return blob, err
}

// getThumbnailPath returns the file path for a cached thumbnail.
func (s *FileServerService) getThumbnailPath(attachment *store.Attachment) (string, error) {
	cacheFolder := filepath.Join(s.Profile.Data, thumbnailCacheFolder)
	if err := os.MkdirAll(cacheFolder, os.ModePerm); err != nil {
		return "", errors.Wrap(err, "failed to create thumbnail cache folder")
	}
	filename := fmt.Sprintf("%s.v2.jpeg", attachment.UID)
	return filepath.Join(cacheFolder, filename), nil
}

func (s *FileServerService) shouldUseOriginalForThumbnail(attachment *store.Attachment) (bool, error) {
	if attachment.Type == "image/heic" || attachment.Type == "image/heif" {
		return true, nil
	}

	if attachment.Type != "image/jpeg" && attachment.Type != "image/jpg" && attachment.Type != "image/png" && attachment.Type != "image/webp" {
		return false, nil
	}

	reader, err := os.Open(s.resolveLocalPath(attachment.Reference))
	if err != nil {
		return false, errors.Wrap(err, "failed to open image for metadata probe")
	}
	defer reader.Close()

	probe, err := io.ReadAll(io.LimitReader(reader, thumbnailMetadataProbeSize))
	if err != nil {
		return false, errors.Wrap(err, "failed to read image metadata probe")
	}

	return hasThumbnailSensitiveMetadata(probe), nil
}

func hasThumbnailSensitiveMetadata(data []byte) bool {
	for _, marker := range [][]byte{
		[]byte("ICC_PROFILE"),
		[]byte("iCCP"),
		[]byte("ICCP"),
		[]byte("cICP"),
		[]byte("mDCv"),
		[]byte("cLLi"),
	} {
		if bytes.Contains(data, marker) {
			return true
		}
	}

	lowerData := strings.ToLower(string(data))
	for _, marker := range []string{
		"hdrgm:",
		"hdr gain map",
		"hdrgainmap",
		"gainmap",
		"ultrahdr",
		"adobe:hdrgainmap",
		"aux:hdr",
		"auxiliaryimagetype",
		"display p3",
		"display-p3",
		"rec.2020",
		"bt.2020",
		"arib-std-b67",
		"smpte st 2084",
	} {
		if strings.Contains(lowerData, marker) {
			return true
		}
	}

	return false
}

// generateThumbnail creates a new thumbnail and saves it to disk.
func (s *FileServerService) generateThumbnail(attachment *store.Attachment, thumbnailPath string) ([]byte, error) {
	// Bound the decode before paying for it: the pixel count is read from
	// the header, and the upload path only enforces it for the formats it
	// re-encodes, so a stored image may still declare far more pixels than
	// the server is willing to allocate.
	if err := s.checkThumbnailSourceBounds(attachment); err != nil {
		return nil, err
	}

	reader, err := os.Open(s.resolveLocalPath(attachment.Reference))
	if err != nil {
		return nil, errors.Wrap(err, "failed to open attachment for thumbnail")
	}
	defer reader.Close()

	img, err := imaging.Decode(reader, imaging.AutoOrientation(true))
	if err != nil {
		return nil, errors.Wrapf(errThumbnailUnsupported, "failed to decode image: %v", err)
	}

	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	thumbnailWidth, thumbnailHeight := calculateThumbnailDimensions(width, height)

	thumbnailImage := imaging.Resize(img, thumbnailWidth, thumbnailHeight, imaging.Lanczos)

	var buf bytes.Buffer
	if err := imaging.Encode(&buf, thumbnailImage, imaging.JPEG, imaging.JPEGQuality(90)); err != nil {
		return nil, errors.Wrap(err, "failed to encode thumbnail")
	}
	if err := os.WriteFile(thumbnailPath, buf.Bytes(), 0644); err != nil {
		return nil, errors.Wrap(err, "failed to save thumbnail")
	}

	return buf.Bytes(), nil
}

// checkThumbnailSourceBounds reads the image header and refuses images whose
// declared dimensions exceed the decode budget.
func (s *FileServerService) checkThumbnailSourceBounds(attachment *store.Attachment) error {
	reader, err := os.Open(s.resolveLocalPath(attachment.Reference))
	if err != nil {
		return errors.Wrap(err, "failed to open image for size probe")
	}
	defer reader.Close()
	if err := imagelimit.CheckReader(io.LimitReader(reader, thumbnailMetadataProbeSize)); err != nil {
		return errors.Wrapf(errThumbnailUnsupported, "thumbnail source exceeds decode bounds: %v", err)
	}
	return nil
}

// calculateThumbnailDimensions calculates the target dimensions for a thumbnail.
// The largest dimension is constrained to thumbnailMaxSize while maintaining aspect ratio.
// Small images are not enlarged.
func calculateThumbnailDimensions(width, height int) (int, int) {
	if max(width, height) <= thumbnailMaxSize {
		return width, height
	}
	if width >= height {
		return thumbnailMaxSize, 0 // Landscape: constrain width.
	}
	return 0, thumbnailMaxSize // Portrait: constrain height.
}

func (s *FileServerService) serveMotionClip(w http.ResponseWriter, r *http.Request, attachment *store.Attachment) error {
	motionMedia := attachment.Payload.GetMotionMedia()
	if motionMedia == nil || motionMedia.Family != storepb.MotionMediaFamily_ANDROID_MOTION_PHOTO || !motionMedia.HasEmbeddedVideo {
		return &httphandler.Error{Code: http.StatusBadRequest, Message: "attachment does not have motion clip"}
	}

	clipBlob, err := s.getOrExtractMotionClip(attachment)
	if err != nil {
		return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to get motion clip", Cause: err}
	}

	setSecurityHeaders(w)
	setMediaHeaders(w, "video/mp4", "video/mp4")
	modTime := time.Unix(attachment.UpdatedTs, 0)
	http.ServeContent(w, r, attachment.UID+".mp4", modTime, bytes.NewReader(clipBlob))
	return nil
}

func (s *FileServerService) getOrExtractMotionClip(attachment *store.Attachment) ([]byte, error) {
	motionPath, err := s.getMotionPath(attachment)
	if err != nil {
		return nil, err
	}

	if blob, err := os.ReadFile(motionPath); err == nil {
		return blob, nil
	}

	blob, err := os.ReadFile(s.resolveLocalPath(attachment.Reference))
	if err != nil {
		return nil, errors.Wrap(err, "failed to read attachment file")
	}

	videoBlob, _ := motionphoto.ExtractVideo(blob)
	if len(videoBlob) == 0 {
		return nil, errors.New("motion video not found")
	}

	if err := os.WriteFile(motionPath, videoBlob, 0644); err != nil {
		return nil, errors.Wrap(err, "failed to cache motion clip")
	}

	return videoBlob, nil
}

func (s *FileServerService) getMotionPath(attachment *store.Attachment) (string, error) {
	cacheFolder := filepath.Join(s.Profile.Data, motionCacheFolder)
	if err := os.MkdirAll(cacheFolder, os.ModePerm); err != nil {
		return "", errors.Wrap(err, "failed to create motion cache folder")
	}

	return filepath.Join(cacheFolder, attachment.UID+".mp4"), nil
}

// =============================================================================
// Authentication & Authorization
// =============================================================================

// checkAttachmentPermission requires ownership of the linked memo or, for an
// unlinked attachment, the file itself.
func (s *FileServerService) checkAttachmentPermission(ctx context.Context, user *store.User, attachment *store.Attachment) error {
	if attachment.MemoID == nil {
		if !access.CanManageAttachment(user, attachment) {
			return &httphandler.Error{Code: http.StatusForbidden, Message: "forbidden access"}
		}
		return nil
	}

	memo, err := s.Store.GetMemo(ctx, &store.FindMemo{ID: attachment.MemoID, ExcludeContent: true})
	if err != nil {
		return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to find memo", Cause: err}
	}
	readContext, err := access.ResolveMemoReadContext(ctx, s.Store, memo, user)
	if err != nil {
		return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to resolve memo access", Cause: err}
	}
	decision := access.CheckMemoReadContext(readContext)
	switch decision.Denial {
	case access.MemoReadDenialNone:
		return nil
	case access.MemoReadDenialNotFound:
		return &httphandler.Error{Code: http.StatusNotFound, Message: "memo not found"}
	default:
		return &httphandler.Error{Code: http.StatusForbidden, Message: "forbidden access"}
	}
}

// getCurrentUser retrieves the current authenticated user from the request.
// Authentication priority: Bearer token (Access Token V2 or PAT) > Refresh token cookie.
func (s *FileServerService) getCurrentUser(ctx context.Context, r *http.Request) (*store.User, error) {
	authHeader := r.Header.Get("Authorization")
	cookieHeader := r.Header.Get("Cookie")
	return s.authenticator.AuthenticateToUser(ctx, authHeader, cookieHeader)
}

// =============================================================================
// Helper Functions
// =============================================================================

// sanitizeContentType converts potentially dangerous MIME types to safe alternatives.
func sanitizeContentType(mimeType string) string {
	contentType := mimeType
	if strings.HasPrefix(contentType, "text/") {
		contentType += "; charset=utf-8"
	}
	// Normalize for case-insensitive lookup.
	if xssUnsafeTypes[strings.ToLower(mimeType)] {
		return "application/octet-stream"
	}
	return contentType
}

// parseDataURI extracts MIME type and decoded data from a data URI.
func parseDataURI(dataURI string) (string, []byte, error) {
	matches := dataURIRegex.FindStringSubmatch(dataURI)
	if len(matches) != 3 {
		return "", nil, errors.New("invalid data URI format")
	}

	imageType := matches[1]
	imageData, err := base64.StdEncoding.DecodeString(matches[2])
	if err != nil {
		return "", nil, errors.Wrap(err, "failed to decode base64 data")
	}

	return imageType, imageData, nil
}

// isMediaType checks if the MIME type is video or audio.
func isMediaType(mimeType string) bool {
	return strings.HasPrefix(mimeType, "video/") || strings.HasPrefix(mimeType, "audio/")
}

// setSecurityHeaders sets common security headers for all responses.
func setSecurityHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline';")
}

// setMediaHeaders sets headers for media file responses.
func setMediaHeaders(w http.ResponseWriter, contentType, originalType string) {
	h := w.Header()
	h.Set("Content-Type", contentType)
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", cacheMaxAge)
	}

	// Support HDR/wide color gamut for images and videos.
	if strings.HasPrefix(originalType, "image/") || strings.HasPrefix(originalType, "video/") {
		h.Set("Color-Gamut", "srgb, p3, rec2020")
	}
}
