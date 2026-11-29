package loginwallpaper

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pkg/errors"
)

const (
	archiveSize   = 8
	archiveURL    = "https://www.bing.com/HPImageArchive.aspx?format=js&idx=0&n=8&mkt=zh-CN"
	imageBaseURL  = "https://www.bing.com/th?id="
	maxImageBytes = 8 << 20
)

var bingImageKey = regexp.MustCompile(`^OHR\.[A-Za-z0-9_-]{1,180}$`)

func newBingClient() *http.Client {
	return &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type archiveImage struct {
	URLBase   string `json:"urlbase"`
	Title     string `json:"title"`
	Copyright string `json:"copyright"`
}

// Only extract a Bing image identifier; upstream data never supplies the destination host or request path.
func (a archiveImage) key() string {
	u, err := url.Parse(a.URLBase)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Path != "/th" {
		return ""
	}
	key := u.Query().Get("id")
	if !bingImageKey.MatchString(key) {
		return ""
	}
	return key
}

func imageID(key string) string {
	digest := sha256.Sum256([]byte(key))
	return hex.EncodeToString(digest[:])
}

func selectImage(images []archiveImage, previous string, recent []string) (archiveImage, string, error) {
	// Prefer never-seen pictures, then the least recently selected one.
	var chosen archiveImage
	key := ""
	best := -1
	for _, item := range images {
		k := item.key()
		if k == "" {
			continue
		}
		id := imageID(k)
		if id == previous {
			continue
		}
		rank := slices.Index(recent, id)
		if rank == -1 {
			return item, k, nil
		}
		if rank > best {
			chosen, key, best = item, k, rank
		}
	}
	if key == "" {
		return archiveImage{}, "", errors.New("Bing has no other valid wallpaper")
	}
	return chosen, key, nil
}

func fetchBing(ctx context.Context, client *http.Client, previous string, recent []string) (*picture, error) {
	data, err := fetchBytes(ctx, client, archiveURL, 128<<10)
	if err != nil {
		return nil, errors.Wrap(err, "get Bing archive")
	}
	var archive struct {
		Images []archiveImage `json:"images"`
	}
	if err := json.Unmarshal(data, &archive); err != nil {
		return nil, errors.Wrap(err, "decode Bing archive")
	}
	item, key, err := selectImage(archive.Images, previous, recent)
	if err != nil {
		return nil, err
	}
	content, err := fetchBytes(ctx, client, imageBaseURL+key+"_1920x1080.jpg", maxImageBytes)
	if err != nil {
		return nil, errors.Wrap(err, "get Bing wallpaper")
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(content))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 1920 || cfg.Height > 1080 {
		return nil, errors.New("invalid Bing wallpaper dimensions or format")
	}
	if _, err := jpeg.Decode(bytes.NewReader(content)); err != nil {
		return nil, errors.Wrap(err, "decode Bing JPEG")
	}
	return &picture{ID: imageID(key), Title: strings.TrimSpace(item.Title), Copyright: strings.TrimSpace(item.Copyright), JPEG: content}, nil
}

func fetchBytes(ctx context.Context, client *http.Client, address string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept-Language", "zh-CN")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.Errorf("unexpected HTTP status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("response exceeds size limit")
	}
	return data, nil
}
