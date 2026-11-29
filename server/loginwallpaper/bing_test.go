package loginwallpaper

import (
	"bytes"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBingSourceAndImageLimits(t *testing.T) {
	var valid bytes.Buffer
	require.NoError(t, jpeg.Encode(&valid, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil))
	var wide bytes.Buffer
	require.NoError(t, jpeg.Encode(&wide, image.NewRGBA(image.Rect(0, 0, 1921, 1)), nil))
	const archive = `{"images":[{"urlbase":"/th?id=OHR.Test_ZH-CN123","title":"Test","copyright":"Bing"}]}`
	for _, tc := range []struct {
		name, metadata string
		data           []byte
		wantError      string
		calls          int
	}{
		{"valid", archive, valid.Bytes(), "", 2},
		{"non-image", archive, []byte("bad"), "invalid Bing wallpaper", 2},
		{"truncated JPEG", archive, valid.Bytes()[:valid.Len()-5], "decode Bing JPEG", 2},
		{"oversized image", archive, make([]byte, maxImageBytes+1), "size limit", 2},
		{"oversized dimensions", archive, wide.Bytes(), "invalid Bing wallpaper", 2},
		{"oversized archive", strings.Repeat("a", (128<<10)+1), nil, "size limit", 1},
		{"bad archive", "{", nil, "decode Bing archive", 1},
		{"foreign destination", `{"images":[{"urlbase":"https://other.example/th?id=OHR.X"}]}`, nil, "no other valid", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, "zh-CN", r.Header.Get("Accept-Language"))
				data := []byte(tc.metadata)
				if calls == 1 {
					require.Equal(t, archiveURL, r.URL.String())
				} else {
					require.Equal(t, "https://www.bing.com/th?id=OHR.Test_ZH-CN123_1920x1080.jpg", r.URL.String())
					data = tc.data
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data)), Header: http.Header{}, Request: r}, nil
			})}
			got, err := fetchBing(t.Context(), client, "", nil)
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
			} else {
				require.NoError(t, err)
				require.Equal(t, "Test", got.Title)
				require.Equal(t, "Bing", got.Copyright)
				require.Equal(t, tc.data, got.JPEG)
			}
			require.Equal(t, tc.calls, calls)
		})
	}
}

func TestSelectionUsesRecentDaysWithoutRepeating(t *testing.T) {
	items := []archiveImage{{URLBase: "/th?id=OHR.New"}, {URLBase: "/th?id=OHR.Older"}, {URLBase: "/th?id=OHR.Oldest"}}
	first, second, third := imageID("OHR.New"), imageID("OHR.Older"), imageID("OHR.Oldest")
	for _, tc := range []struct {
		previous string
		recent   []string
		key      string
	}{
		{"", nil, "OHR.New"},
		{first, []string{first}, "OHR.Older"},
		{second, []string{second, first}, "OHR.Oldest"},
		{third, []string{third, second, first}, "OHR.New"},
	} {
		_, key, err := selectImage(items, tc.previous, tc.recent)
		require.NoError(t, err)
		require.Equal(t, tc.key, key)
	}
}

func TestBingRejectsRedirects(t *testing.T) {
	client := newBingClient()
	calls := 0
	client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, archiveURL, r.URL.String())
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": []string{"https://example.org/image.jpg"}}, Body: http.NoBody, Request: r}, nil
	})
	_, err := fetchBing(t.Context(), client, "", nil)
	require.ErrorContains(t, err, "HTTP status 302")
	require.Equal(t, 1, calls)
}
