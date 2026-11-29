package user

import (
	"bytes"
	"errors"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	_ "golang.org/x/image/webp" // Register the WebP decoder alongside PNG and JPEG.

	"github.com/usememos/memos/internal/imagelimit"
)

// DefaultWallpaperOpacity is the percentage used for the first image.
const DefaultWallpaperOpacity = 45

// MaxWallpaperBytes bounds each private wallpaper upload.
const MaxWallpaperBytes = 10 << 20

// ErrInvalidWallpaper indicates unsupported or corrupt image data.
var ErrInvalidWallpaper = errors.New("a valid JPEG, PNG or WebP image is required")

// Wallpaper describes a stored image without reading or transferring its pixels.
type Wallpaper struct {
	Version string `json:"version"`
	Opacity int    `json:"opacity"`
}

// WallpaperFiles serializes account preference changes in this instance.
type WallpaperFiles struct {
	DataDir string
	mu      sync.Mutex
}

func wallpaperDir(dataDir string, id int32) string {
	return filepath.Join(dataDir, "user-wallpapers", strconv.FormatInt(int64(id), 10))
}

// OpenWallpaper opens the current image for the authenticated account. An open
// file continues to serve the complete original bytes across replacements.
func OpenWallpaper(dataDir string, id int32) (*os.File, error) {
	return os.Open(filepath.Join(wallpaperDir(dataDir, id), "image"))
}

func wallpaperInfo(dir string) (Wallpaper, error) {
	info := Wallpaper{Opacity: DefaultWallpaperOpacity}
	stat, err := os.Stat(filepath.Join(dir, "image"))
	if errors.Is(err, fs.ErrNotExist) {
		return info, nil
	}
	if err != nil {
		return info, err
	}
	info.Version = strconv.FormatInt(stat.ModTime().UnixNano(), 36) + "-" + strconv.FormatInt(stat.Size(), 36)
	b, err := os.ReadFile(filepath.Join(dir, "opacity"))
	if errors.Is(err, fs.ErrNotExist) {
		return info, nil
	}
	if err != nil {
		return info, err
	}
	info.Opacity, err = strconv.Atoi(string(b))
	return info, err
}

// Get reads the appearance metadata of one account.
func (w *WallpaperFiles) Get(id int32) (Wallpaper, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return wallpaperInfo(wallpaperDir(w.DataDir, id))
}

// Replace validates a complete, bounded image before atomically publishing it.
func (w *WallpaperFiles) Replace(id int32, b []byte) (Wallpaper, error) {
	if len(b) > MaxWallpaperBytes {
		return Wallpaper{}, ErrInvalidWallpaper
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || (format != "jpeg" && format != "png" && format != "webp") {
		return Wallpaper{}, ErrInvalidWallpaper
	}
	if err := imagelimit.CheckDimensions(cfg.Width, cfg.Height); err != nil {
		return Wallpaper{}, ErrInvalidWallpaper
	}
	if _, _, err := image.Decode(bytes.NewReader(b)); err != nil {
		return Wallpaper{}, ErrInvalidWallpaper
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	dir := wallpaperDir(w.DataDir, id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return Wallpaper{}, err
	}
	if err := writeWallpaperFile(dir, "image", b); err != nil {
		return Wallpaper{}, err
	}
	return wallpaperInfo(dir)
}

// SetOpacity saves a new percentage for an existing image.
func (w *WallpaperFiles) SetOpacity(id int32, opacity int) (Wallpaper, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	dir := wallpaperDir(w.DataDir, id)
	info, err := wallpaperInfo(dir)
	if err != nil {
		return Wallpaper{}, err
	}
	if info.Version == "" {
		return Wallpaper{}, fs.ErrNotExist
	}
	if err := writeWallpaperFile(dir, "opacity", []byte(strconv.Itoa(opacity))); err != nil {
		return Wallpaper{}, err
	}
	info.Opacity = opacity
	return info, nil
}

// Reset clears the image and restores the default for future uploads.
func (w *WallpaperFiles) Reset(id int32) (Wallpaper, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	dir := wallpaperDir(w.DataDir, id)
	defaults := Wallpaper{Opacity: DefaultWallpaperOpacity}
	// Detach both the image and its opacity in one rename. Reusing this
	// private slot also finishes a reset interrupted after that rename.
	discarded := dir + ".removed"
	if err := os.RemoveAll(discarded); err != nil {
		return Wallpaper{}, err
	}
	if err := os.Rename(dir, discarded); errors.Is(err, fs.ErrNotExist) {
		return defaults, nil
	} else if err != nil {
		return Wallpaper{}, err
	}
	return defaults, os.RemoveAll(discarded)
}

// A fixed staging path under the write lock is replaced on retry after a crash.
func writeWallpaperFile(dir, name string, data []byte) error {
	pending := filepath.Join(dir, ".pending")
	if err := os.Remove(pending); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	file, err := os.OpenFile(pending, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(pending)
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(pending, filepath.Join(dir, name))
}
