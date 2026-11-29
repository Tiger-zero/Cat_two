package test

import (
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/proto/gen/api/apiconnect"
)

// Isolate the suite's real server boots from the live Bing service. Local HTTP
// still uses the normal transport, including the MCP and inbox fixtures.
func TestMain(m *testing.M) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	proxy := transport.Proxy
	transport.Proxy = func(req *http.Request) (*url.URL, error) {
		if req.URL.Hostname() == "www.bing.com" {
			return nil, errors.New("Bing is offline in server tests")
		}
		return proxy(req)
	}
	http.DefaultTransport = transport
	m.Run()
}

func TestAnonymousLoginWallpaperHonorsSavedSettingOffline(t *testing.T) {
	root := t.TempDir()
	cache := filepath.Join(root, "cache", "login-wallpaper")
	require.NoError(t, os.MkdirAll(cache, 0700))
	id := strings.Repeat("f", 64)
	file, err := os.Create(filepath.Join(cache, id+".jpg"))
	require.NoError(t, err)
	require.NoError(t, jpeg.Encode(file, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil))
	require.NoError(t, file.Close())
	index, err := json.Marshal(map[string]any{"id": id, "title": "Pinned landscape", "selectedAt": time.Now().Add(-8 * 24 * time.Hour).UTC()})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(cache, "current.json"), index, 0600))
	inst := bootInstance(t.Context(), t, instanceOptions{dataDir: root, personal: true})
	const meta = "/auth/wallpaper"
	path := meta + "/image?v=" + id
	check := func(want int) {
		t.Helper()
		for _, endpoint := range []string{meta, path} {
			resp, err := inst.client.Get(inst.baseURL + endpoint)
			require.NoError(t, err)
			require.Equal(t, want, resp.StatusCode)
			if want == http.StatusOK && endpoint == path {
				require.Equal(t, "private, no-cache", resp.Header.Get("Cache-Control"))
				require.Equal(t, "image/jpeg", resp.Header.Get("Content-Type"))
				_, err = jpeg.Decode(resp.Body)
				require.NoError(t, err)
			} else {
				require.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
			}
			require.NoError(t, resp.Body.Close())
		}
	}
	check(http.StatusOK)
	inst.createAdmin(t)
	token := inst.signIn(t)
	for _, disabled := range []bool{true, false} {
		code, body := inst.connect(t, apiconnect.InstanceServiceUpdateInstanceSettingProcedure, token, map[string]any{
			"instanceSetting": map[string]any{"name": "instance/settings/GENERAL", "generalSetting": map[string]bool{"disableLoginWallpaper": disabled}},
			"updateMask":      "generalSetting.disableLoginWallpaper",
		})
		require.Equal(t, http.StatusOK, code, string(body))
		if disabled {
			check(http.StatusNotFound)
		} else {
			check(http.StatusOK)
		}
	}
}
