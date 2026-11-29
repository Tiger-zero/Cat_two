// Command checksqlite compares the SQLite engine linked into Cat_two with upstream releases.
package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
	_ "modernc.org/sqlite" // Register the same database/sql driver used by the application.
)

const (
	downloadURL = "https://sqlite.org/download.html"
	changesURL  = "https://sqlite.org/changes.html"
	maxPageSize = 2 << 20
)

var (
	errEngine   = errors.New("无法读取内置引擎版本")
	errDownload = errors.New("无法核实官方下载页")
	errHistory  = errors.New("无法核实官方补丁说明")
	versionText = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+){2,3}$`)
	// The official download page documents these PRODUCT CSV lines as its stable interface for scripts.
	coreProduct    = regexp.MustCompile(`(?m)^PRODUCT,([^,\r\n]+),(?:[0-9]{4}/)?sqlite-amalgamation-[0-9]+\.zip,`)
	releaseHeading = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}\s+\(([0-9]+(?:\.[0-9]+){2,3})\)$`)
	// SQLite publishes prose, not severity ratings. These signals suggest a review of the upstream notes.
	importantNote = regexp.MustCompile(`(?i)\b(?:` +
		`CVE-[0-9]{4}-[0-9]+|(?:security|critical) (?:fix(?:es)?|issue|bug|patch|update)|vulnerabilit(?:y|ies)|` +
		`(?:database|data|index|memory) corruption|corrupt(?:s|ing)? (?:the |a |an )?(?:database|index)|data loss|loss of data|` +
		`(?:heap[- ]buffer|stack[- ]buffer|buffer) overflow|out[- ]of[- ]bounds|use[- ]after[- ]free|` +
		`(?:upgrade|upgrading|update|updating) (?:is |are )?(?:strongly |urgently )?(?:recommended|advised)|` +
		`(?:recommend(?:ed)?|advis(?:e|ed)) (?:that .*? )?(?:to |immediate |immediately )?(?:upgrade|upgrading|updat(?:e|ing))|` +
		`urgent(?:ly)? (?:patch|upgrade|update))\b`)
)

type result struct {
	Current, Latest, Kind, ImportantVersion string
}

func version(value string) ([4]int, error) {
	var v [4]int
	if !versionText.MatchString(value) {
		return v, errors.New("unrecognized SQLite version")
	}
	for i, part := range strings.Split(value, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return v, errors.New("invalid SQLite version number")
		}
		v[i] = n
	}
	return v, nil
}

func check(current string, download io.Reader, loadChanges func() (io.Reader, error)) (result, error) {
	r := result{Current: current}
	local, err := version(current)
	if err != nil {
		return r, errEngine
	}
	data, err := io.ReadAll(download)
	if err != nil {
		return r, errDownload
	}
	rows := coreProduct.FindAllSubmatch(data, -1)
	if len(rows) != 1 {
		return r, errDownload
	}
	upstream, err := version(string(rows[0][1]))
	if err != nil {
		return r, errDownload
	}
	r.Latest = string(rows[0][1])
	switch {
	case local == upstream:
		r.Kind = "current"
	case slices.Compare(local[:], upstream[:]) > 0:
		r.Kind = "ahead"
	case local[0] != upstream[0] || local[1] != upstream[1]:
		r.Kind = "feature"
	default:
		if loadChanges == nil {
			return r, errHistory
		}
		page, err := loadChanges()
		if err != nil || page == nil {
			return r, errHistory
		}
		r.ImportantVersion, err = importantPatch(page, local, upstream)
		if err != nil {
			return r, errHistory
		}
		r.Kind = "patch"
		if r.ImportantVersion != "" {
			r.Kind = "important"
		}
	}
	return r, nil
}

func nodeText(n *html.Node) string {
	var text strings.Builder
	for child := range n.Descendants() {
		if child.Type == html.TextNode {
			text.WriteString(child.Data)
			text.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(text.String()), " ")
}

func importantPatch(page io.Reader, local, upstream [4]int) (string, error) {
	doc, err := html.Parse(page)
	if err != nil {
		return "", err
	}
	var active, foundCurrent, foundLatest, hasNotes bool
	var release, newestImportant [4]int
	var releaseName, important string
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.Data {
		case "h3":
			if active && !hasNotes {
				return "", errors.New("empty SQLite release notes")
			}
			active, hasNotes = false, false
			match := releaseHeading.FindStringSubmatch(nodeText(n))
			if match == nil {
				continue
			}
			v, err := version(match[1])
			if err != nil {
				return "", err
			}
			release, releaseName = v, match[1]
			foundCurrent = foundCurrent || v == local
			foundLatest = foundLatest || v == upstream
			active = slices.Compare(v[:], local[:]) > 0 && slices.Compare(v[:], upstream[:]) <= 0
		case "li":
			if !active {
				continue
			}
			note := nodeText(n)
			if note == "" || strings.HasPrefix(note, "SQLITE_SOURCE_ID:") || strings.HasPrefix(note, "SHA3-256") {
				continue
			}
			hasNotes = true
			if slices.Compare(release[:], newestImportant[:]) > 0 && importantNote.MatchString(note) {
				newestImportant, important = release, releaseName
			}
		default:
			continue
		}
	}
	if !foundCurrent || !foundLatest || (active && !hasNotes) {
		return "", errors.New("release history does not cover the requested versions")
	}
	return important, nil
}

func fetch(ctx context.Context, client *http.Client, url string) (io.Reader, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("upstream did not return HTTP 200")
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxPageSize+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxPageSize {
		return nil, errors.New("oversize upstream page")
	}
	return bytes.NewReader(body), nil
}

func run(ctx context.Context, client *http.Client, stdout, summary io.Writer, actions bool) error {
	r := result{Current: "未知", Latest: "未知"}
	db, err := sql.Open("sqlite", ":memory:")
	if err == nil {
		defer db.Close()
		err = db.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&r.Current)
	}
	if err != nil {
		err = errEngine
	} else if page, fetchErr := fetch(ctx, client, downloadURL); fetchErr != nil {
		err = errDownload
	} else {
		r, err = check(r.Current, page, func() (io.Reader, error) { return fetch(ctx, client, changesURL) })
	}

	var message string
	link := changesURL
	switch r.Kind {
	case "current":
		message = "内置引擎与官方稳定版一致。"
	case "ahead":
		message = "内置引擎版本高于官方页面所列版本。"
	case "feature":
		message = "SQLite 发布了新的主版本或次版本，建议评估升级。"
	case "important":
		message = fmt.Sprintf("SQLite %s 的官方说明提到重要修复，建议核对影响范围并评估升级。", r.ImportantVersion)
		link += "#version_" + strings.ReplaceAll(r.ImportantVersion, ".", "_")
	case "patch":
		message = "有新的补丁版本，官方记录中未发现重要修复提示。"
	default:
		message = fmt.Sprintf("SQLite 版本检查未完成（%s）。", err)
	}
	if r.Latest == "" {
		r.Latest = "未知"
	}
	body := fmt.Sprintf("%s 内置 %s，官方稳定版 %s。", message, r.Current, r.Latest)
	if _, writeErr := fmt.Fprintf(stdout, "%s %s\n", body, link); writeErr != nil {
		return writeErr
	}
	if !actions {
		return nil
	}
	if err != nil || r.Kind == "important" || r.Kind == "feature" {
		if _, writeErr := fmt.Fprintf(stdout, "::warning title=SQLite 版本检查::%s %s\n", body, link); writeErr != nil {
			return writeErr
		}
	}
	_, err = fmt.Fprintf(summary, "### SQLite 版本检查\n\n%s [官方下载](%s) · [发布记录](%s)\n", body, downloadURL, link)
	return err
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// Limit the release check to the two configured official URLs, including redirects.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	actions := os.Getenv("GITHUB_ACTIONS") == "true"
	summary := io.Discard
	if path := os.Getenv("GITHUB_STEP_SUMMARY"); actions && path != "" {
		file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
		if err != nil {
			fmt.Fprintln(os.Stderr, "::warning title=SQLite 版本检查::无法写入检查摘要。")
		} else {
			defer file.Close()
			summary = file
		}
	}
	if err := run(ctx, client, os.Stdout, summary, actions); err != nil {
		fmt.Fprintln(os.Stderr, "无法写入 SQLite 版本检查结果。")
	}
}
