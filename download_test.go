package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const asset = "https://b3logfile.com/file/2026/test.zip"

func TestDownload(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "out", "test.zip")
	c := fake(t, func(r *http.Request) string {
		if r.Method != "GET" || r.URL.String() != asset+"?v=1" {
			t.Fatal(r.URL)
		}
		return "zip data"
	})
	for _, name := range []string{dest, strings.TrimSuffix(dest, ".zip") + "-1.zip"} {
		out, err := runWithTokens(c, func(string) string { t.Fatal("read token"); return "" }, "", "download", asset+"?v=1#x", "-o", dest, "--json")
		var file downloadResult
		if err != nil || json.Unmarshal([]byte(out), &file) != nil || file.Path != name || file.Bytes != 8 {
			t.Fatal(out, err)
		}
		if b, err := os.ReadFile(name); err != nil || string(b) != "zip data" {
			t.Fatal(err)
		}
	}
}

func TestDownloadHosts(t *testing.T) {
	c := fake(t, func(r *http.Request) string { t.Fatal("unexpected request", r.URL); return "" })
	for _, raw := range []string{"http://b3logfile.com/file/a", "https://b3logfile.com.evil.test/file/a", "https://user@assets.liuyun.io/file/a", "https://assets.liuyun.io:1234/file/a", "https://ld246.com/api/v2/user", "https://assets.liuyun.io/file/%2e%2e/z", "https://b3logfile.com/file/x%5cy", "https://assets.liuyun.io/file/"} {
		if _, err := run(c, "", "download", raw); err == nil {
			t.Fatal(raw)
		}
	}
	if _, err := run(c, "", "download", asset, "--site", "liuyun"); err == nil {
		t.Fatal("conflicting site")
	}
	for _, raw := range []string{"https://ld246.com/upload/file/a.zip", "https://liuyun.io/upload/file/a.zip", "https://assets.b3logfile.com/file/a.zip", "https://assets.liuyun.io/file/a.zip"} {
		if u, _ := attachmentURL(raw); u == nil {
			t.Fatal(raw)
		}
	}
}

func TestDownloadDiscussion(t *testing.T) {
	dir := t.TempDir()
	calls := 0
	c := fake(t, func(r *http.Request) string {
		if r.URL.Host != "liuyun.io" {
			if r.URL.Host != "assets.liuyun.io" {
				t.Fatal(r.URL)
			}
			calls++
			return r.URL.Path
		}
		if r.URL.Path != "/api/v2/article/1" {
			t.Fatal(r.URL)
		}
		page := r.URL.Query().Get("p")
		child := ""
		if page == "2" {
			child = `,"commentComment2s":[{"oId":"4","comment2Content":"[file][id]\n\n[id]: https://assets.liuyun.io/file/child.zip"}]`
		}
		return fmt.Sprintf(`{"code":0,"data":{"format":"markdown","pagination":{"paginationPageCount":2},"article":{"oId":"1","articleContent":"![img](https://assets.liuyun.io/file/a.png)","articleComments":[{"oId":"%s","commentContent":"[a](https://assets.liuyun.io/file/a.png#frag) [zip](https://assets.liuyun.io/file/%s/log.zip)"%s}]}}}`, page, page, child)
	})
	out, err := run(c, "", "article", "view", "https://liuyun.io/article/1", "--all", "--download-dir", dir, "--json")
	var result item
	if err != nil || json.Unmarshal([]byte(out), &result) != nil || calls != 4 || len(result.Downloads) != 4 {
		t.Fatal(err, calls, out)
	}
	for n, name := range []string{"a.png", "log.zip", "log-1.zip", "child.zip"} {
		if result.Downloads[n].Path != filepath.Join(dir, name) {
			t.Fatal(result.Downloads)
		}
	}
}

func TestAttachmentLinks(t *testing.T) {
	body := "`[skip](" + asset + ")`\n\n```\n" + asset + "\n```\n\n[ext](https://example.com/file/a.png)\n\n" + asset + "?a=1&b=2"
	links, err := attachmentLinks(item{Body: body}, false)
	if err != nil || len(links) != 1 || links[0].RawQuery != "a=1&b=2" {
		t.Fatal(links, err)
	}
	links, err = attachmentLinks(item{Body: `<pre><a href="` + asset + `">skip</a></pre><img data-src="https://assets.liuyun.io/file/%E5%9B%BE.png"><video><source src="https://assets.b3logfile.com/file/b.mp4"></video>`}, true)
	if err != nil || len(links) != 2 || downloadName(links[0]) != "图.png" {
		t.Fatal(links, err)
	}
}

func TestDownloadFailure(t *testing.T) {
	u, _ := url.Parse(asset)
	dir := t.TempDir()
	for _, tc := range []struct {
		code   int
		body   string
		broken bool
	}{
		{302, "redirect", false}, {404, "error", false}, {200, "<html>", false}, {200, "", false}, {200, "123456789", false}, {200, strings.Repeat("x", 1024), true},
	} {
		c := newClient()
		c.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != asset || r.Header.Get("Authorization") != "" {
				t.Fatal(r.URL)
			}
			var body io.Reader = strings.NewReader(tc.body)
			if tc.broken {
				body = io.MultiReader(body, brokenDownload{})
			}
			return &http.Response{StatusCode: tc.code, Body: io.NopCloser(body), ContentLength: -1, Header: http.Header{"Location": {"https://example.com/other"}}}, nil
		})
		limit := int64(8)
		if tc.broken {
			limit = 2048
		}
		if _, err := c.download(u, filepath.Join(dir, "tmp.zip"), limit); err == nil {
			t.Fatal(tc)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) > 0 {
			t.Fatal(entries, err)
		}
	}
}

type brokenDownload struct{}

func (brokenDownload) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
