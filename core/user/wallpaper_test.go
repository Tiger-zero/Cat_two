package user

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"io/fs"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWallpaperConcurrentReadersSeeCompleteReplacements(t *testing.T) {
	w := WallpaperFiles{DataDir: t.TempDir()}
	const owner = 5
	images := make([][]byte, 2)
	for i := range images {
		frame := image.NewGray(image.Rect(0, 0, 16, 16))
		frame.SetGray(0, 0, color.Gray{Y: uint8(i * 255)})
		var buf bytes.Buffer
		require.NoError(t, jpeg.Encode(&buf, frame, nil))
		images[i] = buf.Bytes()
	}
	_, err := w.Replace(owner, images[0])
	require.NoError(t, err)
	var group sync.WaitGroup
	group.Go(func() {
		for range 5 {
			if _, err := w.Reset(owner); err != nil {
				t.Error(err)
			}
			for _, b := range images {
				if _, err := w.Replace(owner, b); err != nil {
					t.Error(err)
				}
			}
		}
	})
	group.Go(func() {
		for i := range 30 {
			if _, err := w.SetOpacity(owner, i); err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Error(err)
			}
			file, err := OpenWallpaper(w.DataDir, owner)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				t.Error(err)
				return
			}
			b, readErr := io.ReadAll(file)
			if err := errors.Join(readErr, file.Close()); err != nil {
				t.Error(err)
			}
			if !bytes.Equal(b, images[0]) && !bytes.Equal(b, images[1]) {
				t.Error("read a partially replaced wallpaper")
			}
		}
	})
	group.Wait()
}
