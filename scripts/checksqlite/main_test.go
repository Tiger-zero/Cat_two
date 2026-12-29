package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sqlitedriver "github.com/ncruces/go-sqlite3/driver"
	"github.com/stretchr/testify/require"
)

// SQLite publishes these CSV rows inside an HTML comment for release tools.
func downloadPage(version, number string) string {
	return fmt.Sprintf(`<!-- Download product data for scripts to read
PRODUCT,VERSION,RELATIVE-URL,SIZE-IN-BYTES,SHA3-HASH
PRODUCT,%s,2026/sqlite-amalgamation-%s.zip,2990966,92281c86e2957f9b9305890f9ac04204caa7b677cc868dc326d942689df28e30
-->`, version, number)
}

type releaseNote struct{ version, detail string }

func changesPage(notes ...releaseNote) string {
	var page strings.Builder
	for _, note := range notes {
		fmt.Fprintf(&page, "<a name=\"version_%s\"></a>\n<h3>2026-10-16 (%s)</h3><p><ol class='lessindent'>\n<li>%s\n</ol></p>\n",
			strings.ReplaceAll(note.version, ".", "_"), note.version, note.detail)
	}
	return page.String()
}

func TestCheckRelease(t *testing.T) {
	const routine = "Improve query planner estimates."
	const important = "Fix a bug that could cause database corruption."
	for _, tc := range []struct {
		name, current, latest, number, want, importantVersion string
		history                                               []releaseNote
	}{
		{"same version", "3.54.1", "3.54.1", "3540100", "current", "", nil},
		{"engine ahead of download", "3.54.10", "3.54.9", "3540900", "ahead", "", nil},
		{"new feature series", "3.54.9", "3.55.0", "3550000", "feature", "", nil},
		{"numeric patch order", "3.54.9", "3.54.10", "3541000", "patch", "", []releaseNote{
			{"3.54.10", routine}, {"3.54.9", important},
		}},
		{"important patch", "3.54.0", "3.54.1", "3540100", "important", "3.54.1", []releaseNote{
			{"3.54.1", important}, {"3.54.0", routine}, {"3.14", "The SQLite pi release."}, {"1.0", "Initial release."},
		}},
		{"later routine patch includes important fixes", "3.54.0", "3.54.3", "3540300", "important", "3.54.2", []releaseNote{
			{"3.54.3", routine}, {"3.54.2", important}, {"3.54.1", important}, {"3.54.0", routine},
		}},
		{"four component patch", "3.54.1", "3.54.1.2", "3540102", "patch", "", []releaseNote{
			{"3.54.1.2", routine}, {"3.54.1.1", routine}, {"3.54.1", important},
		}},
		{"backport published after latest", "3.54.0.1", "3.54.1", "3540100", "important", "3.54.1", []releaseNote{
			{"3.54.0.1", routine}, {"3.54.1", important}, {"3.54.0", routine},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var loadHistory func() (io.Reader, error)
			if tc.history != nil {
				loadHistory = func() (io.Reader, error) {
					return strings.NewReader(changesPage(tc.history...)), nil
				}
			}
			result, err := check(tc.current, strings.NewReader(downloadPage(tc.latest, tc.number)), loadHistory)
			require.NoError(t, err)
			require.Equal(t, tc.want, result.Kind)
			require.Equal(t, tc.current, result.Current)
			require.Equal(t, tc.latest, result.Latest)
			require.Equal(t, tc.importantVersion, result.ImportantVersion)
		})
	}
}

func TestUnrecognizedOfficialPage(t *testing.T) {
	validDownload := downloadPage("3.54.1", "3540100")
	for _, tc := range []struct {
		name, download, history string
		want                    error
	}{
		{"download format changed", "<p>Version 3.55.0 will be available soon.</p>", "", errDownload},
		{"release notes format changed", validDownload, "<p>Important announcements</p>", errHistory},
		{"release notes still show old version", validDownload, changesPage(releaseNote{"3.54.0", "Initial release."}), errHistory},
		{"latest has only source hash", validDownload, changesPage(releaseNote{"3.54.1", "SQLITE_SOURCE_ID: test-id"}, releaseNote{"3.54.0", "Initial release."}), errHistory},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := check("3.54.0", strings.NewReader(tc.download), func() (io.Reader, error) {
				return strings.NewReader(tc.history), nil
			})
			require.ErrorIs(t, err, tc.want)
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func TestActionsReport(t *testing.T) {
	db, err := sqlitedriver.Open(":memory:")
	require.NoError(t, err)
	defer db.Close()
	var current string
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT sqlite_version()").Scan(&current))
	v, err := version(current)
	require.NoError(t, err)
	patch := fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]+1)
	number := fmt.Sprintf("%d%02d%02d00", v[0], v[1], v[2]+1)
	for _, tc := range []struct {
		name, note, summary, reason string
		wantWarning                 bool
	}{
		{"routine", "Minor query planner fix.", "有新的补丁", "", false},
		{"important", "Fix a possible <b>heap-buffer overflow</b> on 32-bit builds.", "重要修复", changesURL + "#version_" + strings.ReplaceAll(patch, ".", "_"), true},
		{"offline", "", "未完成", "无法核实官方补丁说明", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				response := httptest.NewRecorder()
				switch request.URL.String() {
				case downloadURL:
					fmt.Fprint(response, downloadPage(patch, number))
				case changesURL:
					if tc.note == "" {
						http.Error(response, "upstream temporarily offline", http.StatusServiceUnavailable)
					} else {
						fmt.Fprint(response, changesPage(releaseNote{patch, tc.note}, releaseNote{current, "Initial release."}))
					}
				default:
					t.Fatalf("unexpected URL %s", request.URL)
				}
				return response.Result(), nil
			})}
			var log, summary bytes.Buffer
			require.NoError(t, run(t.Context(), client, &log, &summary, true))
			require.Equal(t, tc.wantWarning, strings.Contains(log.String(), "::warning"))
			for _, value := range []string{current, patch, tc.summary} {
				require.Contains(t, summary.String(), value)
			}
			if tc.reason != "" {
				require.Contains(t, summary.String(), tc.reason)
				require.Contains(t, log.String(), tc.reason)
			}
		})
	}
}
