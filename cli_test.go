package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const origin = "https://ld246.com"

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
func fake(t *testing.T, handle func(*http.Request) string) *client {
	t.Helper()
	c := &client{token: "test-secret", http: &http.Client{}}
	c.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if token := map[string]string{"ld246.com": "test-secret", "liuyun.io": "ly-secret"}[r.URL.Host]; token != "" {
			if r.URL.Scheme != "https" || r.Header.Get("Authorization") != "token "+token || r.UserAgent() != "SiYuan-Coding-Agent" {
				t.Fatal("missing authentication or UA")
			}
		} else if r.Header.Get("Authorization") != "" {
			t.Fatal("token sent to image host")
		}
		body := handle(r)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	return c
}
func run(c *client, stdin string, args ...string) (string, error) {
	return runWithTokens(c, func(key string) string {
		return map[string]string{"LD_TOKEN": c.token, "LIUYUN_TOKEN": "ly-secret"}[key]
	}, stdin, args...)
}
func runWithTokens(base *client, tokenFor func(string) string, stdin string, args ...string) (string, error) {
	c := *base
	cmd := root(&c, tokenFor)
	cmd.SetArgs(args)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetIn(strings.NewReader(stdin))
	err := cmd.Execute()
	return out.String(), err
}
func payload(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	var o map[string]any
	if err := json.NewDecoder(r.Body).Decode(&o); err != nil {
		t.Fatal(err)
	}
	return o
}

func TestVersion(t *testing.T) {
	out, err := run(&client{}, "", "--version")
	if err != nil || strings.TrimSpace(out) != "ld246 version "+version {
		t.Fatal(out, err)
	}
}

func TestTargets(t *testing.T) {
	for _, tt := range []struct {
		k, url string
		want   target
	}{
		{"article", "123", target{article: "123"}},
		{"comment", origin + "/article/1/comment/2#comments", target{"1", "2", "", "ld246"}},
		{"comment", origin + "/article/1?p=3#2", target{"1", "2", "", "ld246"}},
		{"comment2", origin + "/article/1/comment/2#comment2-3", target{"1", "2", "3", "ld246"}},
	} {
		got, err := parseTarget(tt.k, tt.url)
		if err != nil || got != tt.want {
			t.Fatal(tt, got, err)
		}
	}
	for _, bad := range []string{"-1", origin + "/article/1", "https://ld246.com.example/article/1#2", origin + "/article/1/comment/2#3", origin + "/article/1/comment/2#comment2-3"} {
		if _, err := parseTarget("comment", bad); err == nil {
			t.Fatal(bad)
		}
	}
}

const parent = `{"code":0,"data":{"comment":{"oId":"2","commentOnArticleId":"1","commentContent":"原文"}}}`

func TestReplyOnceAndVerify(t *testing.T) {
	writes, reads := 0, 0
	c := fake(t, func(r *http.Request) string {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v2/comment/2":
			return parent
		case "POST /api/v2/comment":
			writes++
			p := payload(t, r)
			if p["articleId"] != "1" || p["commentOriginalCommentId"] != "2" || p["commentContentType"] != "markdown" || p["commentContent"] != "**好**\n" {
				t.Fatal(p)
			}
			return `{"code":0,"data":"3"}`
		case "GET /api/v2/comment/3":
			reads++
			if reads < 3 {
				return `{"code":1}`
			}
			return `{"code":0,"data":{"comment":{"oId":"3","commentOnArticleId":"1","commentOriginalCommentId":"2","commentContent":"**好** "}}}`
		}
		t.Fatal(r.URL)
		return ""
	})
	out, err := run(c, "\ufeff**好**\r\n", "comment", "reply", origin+"/article/1#2", "-F", "-", "--json")
	if err != nil || writes != 1 || reads != 3 || !strings.Contains(out, `"verified":true`) || !strings.Contains(out, "/article/1/comment/3#comments") {
		t.Fatal(out, err, writes, reads)
	}
	if _, err = run(c, "", "comment", "reply", origin+"/article/9#2", "-b", "no"); err == nil || writes != 1 {
		t.Fatal("mismatched target")
	}
}

func TestUnknownResultNeverResubmits(t *testing.T) {
	for _, response := range []string{`{"code":0}`, `{"code":0,"data":"3"}`, `<html>error</html>`, `{"code":-1,"msg":"test-secret"}`} {
		posts := 0
		c := fake(t, func(r *http.Request) string {
			if r.Method == "POST" {
				posts++
				return response
			}
			return `{"code":1}`
		})
		out, err := run(c, "", "comment", "create", "1", "-b", "内容")
		if err == nil || posts != 1 || strings.Contains(err.Error()+out, "test-secret") {
			t.Fatal(posts, err)
		}
	}
}

func TestNestedAndEdit(t *testing.T) {
	for _, kind := range []string{"comment", "comment2"} {
		writes := 0
		c := fake(t, func(r *http.Request) string {
			if r.Method == "PUT" {
				writes++
				p := payload(t, r)
				if p[kind+"Content"] != "新正文" || p[kind+"ContentType"] != "markdown" || p["commentVisible"] != nil || p["commentId"] != nil {
					t.Fatal(p)
				}
				return `{"code":0}`
			}
			if kind == "comment" {
				return strings.ReplaceAll(parent, "原文", "新正文")
			}
			return `{"code":0,"data":{"comment2":{"oId":"2","commentOnArticleId":"1","comment2OnCmtId":"8","comment2Content":"新正文"}}}`
		})
		out, err := run(c, "", kind, "edit", "2", "-b", "新正文")
		if err != nil || writes != 1 {
			t.Fatal(out, err)
		}
	}
	c := fake(t, func(r *http.Request) string {
		if r.Method == "POST" {
			p := payload(t, r)
			if p["commentId"] != "2" || p["comment2ContentType"] != "markdown" {
				t.Fatal(p)
			}
			return `{"code":0,"data":"3"}`
		}
		if r.URL.Path == "/api/v2/comment/2" {
			return parent
		}
		return `{"code":0,"data":{"comment2":{"oId":"3","commentOnArticleId":"1","comment2OnCmtId":"2","comment2Content":"一 二 "}}}`
	})
	out, err := run(c, "", "comment2", "create", "2", "-b", "一\n二")
	if err != nil || !strings.Contains(out, "#comment2-3") {
		t.Fatal(out, err)
	}
}

func TestArticle(t *testing.T) {
	file := filepath.Join(t.TempDir(), "中文.md")
	if err := os.WriteFile(file, []byte("# 内容"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"create", "edit"} {
		c := fake(t, func(r *http.Request) string {
			if r.Method == "GET" {
				return `{"code":0,"data":{"format":"markdown","article":{"oId":"1","articleTitle":"测试","articleTags":"标签","articleType":1,"articleContent":"# 内容","articleRewardPoint":42}}}`
			}
			p := payload(t, r)
			if p["articleTitle"] != "测试" || p["articleTags"] != "标签" || p["articleContentType"] != "markdown" || p["articleContent"] != "# 内容" {
				t.Fatal(p)
			}
			if action == "edit" && (p["articleType"] != float64(1) || p["articleRewardPoint"] != float64(42)) {
				t.Fatal(p)
			}
			return `{"code":0,"data":"1"}`
		})
		args := []string{"article", action, "-F", file}
		if action == "edit" {
			args = append(args, "1")
		} else {
			args = append(args, "--title", "测试", "--tags", "标签")
		}
		out, err := run(c, "", args...)
		if err != nil || !strings.Contains(out, "/article/1") {
			t.Fatal(out, err)
		}
	}
}

func TestPageAndFormat(t *testing.T) {
	c := fake(t, func(r *http.Request) string {
		q := r.URL.Query()
		if q.Get("format") == "html" {
			return `{"code":0,"data":{"article":{"oId":"1","articleContent":"<p>内容</p>"}}}`
		}
		return `{"code":0,"data":{"format":"markdown","pagination":{"paginationPageCount":2},"article":{"oId":"1","articleContent":"**内容**","articleComments":[{"oId":"` + q.Get("p") + `","commentContent":"好","commentIP":"omit","commentComment2s":[{"oId":"42","comment2Content":"评论"}]}]}}}`
	})
	out, err := run(c, "", "article", "view", "1", "--all", "--json")
	if err != nil || strings.Contains(out, "omit") || strings.Count(out, "评论") != 2 || !strings.Contains(out, "**内容**") {
		t.Fatal(out, err)
	}
	out, err = run(c, "", "article", "view", "1", "--raw", "--html")
	if err != nil || out != "<p>内容</p>" {
		t.Fatal(out, err)
	}
}

func TestUpload(t *testing.T) {
	for host, target := range map[string]string{"ld246.com": "1", "liuyun.io": "https://liuyun.io/article/1"} {
		t.Run(host, func(t *testing.T) { testUpload(t, host, target) })
	}
}

func testUpload(t *testing.T, host, target string) {
	dir := t.TempDir()
	png := "\x89PNG\r\n\x1a\n"
	for _, f := range []string{"a.png", "图.png"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(png), 0600); err != nil {
			t.Fatal(err)
		}
	}
	reads := 0
	var content string
	c := fake(t, func(r *http.Request) string {
		if r.URL.Host != host && r.URL.Host != "cdn.example" {
			t.Fatal(r.URL)
		}
		switch r.URL.Path {
		case "/upload/editor":
			if err := r.ParseMultipartForm(1024); err != nil || len(r.MultipartForm.File["file[]"]) != 2 {
				t.Fatal(err)
			}
			return `{"code":0,"data":{"errFiles":[],"succMap":{"图.png":"https://cdn.example/b","a.png":"https://cdn.example/a"}}}`
		case "/a", "/b":
			reads++
			return png
		case "/api/v2/comment":
			content = payload(t, r)["commentContent"].(string)
			return `{"code":0,"data":"3"}`
		case "/api/v2/comment/3":
			b, _ := json.Marshal(content)
			return `{"code":0,"data":{"comment":{"oId":"3","commentOnArticleId":"1","commentContent":` + string(b) + `}}}`
		}
		t.Fatal(r.URL)
		return ""
	})
	_, err := run(c, "", "comment", "create", target, "-b", "截图", "--image", filepath.Join(dir, "a.png"), "--image", filepath.Join(dir, "图.png"))
	if err != nil || reads != 4 || content != "截图\n\n![a.png](https://cdn.example/a)\n\n![图.png](https://cdn.example/b)" {
		t.Fatal(content, err, reads)
	}
}

func TestNetworkFailure(t *testing.T) {
	n := 0
	c := &client{token: "secret", http: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { n++; return nil, errors.New("timeout") })}}
	if _, err := run(c, "", "comment", "create", "1", "-b", "x"); n != 1 || err == nil || !strings.Contains(err.Error(), "勿重复发送") {
		t.Fatal(n, err)
	}
}

func TestMissingDiscussionStopsAfterOneRequest(t *testing.T) {
	for _, tc := range []struct{ kind, link, path string }{
		{"comment", "/article/1/comment/2#comments", "/api/v2/comment/2"},
		{"comment2", "/article/1/comment/2#comment2-3", "/api/v2/comment2/3"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			calls := 0
			c := &client{token: "test-secret", http: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "GET" || r.URL.Path != tc.path {
					t.Fatal(r.Method, r.URL)
				}
				return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
			})}}
			out, err := run(c, "", tc.kind, "view", origin+tc.link, "--raw")
			if calls != 1 || out != "" || err == nil || !strings.Contains(err.Error(), "HTTP 404") {
				t.Fatal(calls, out, err)
			}
		})
	}
}

func TestArticleRequiresMarkdownWhenRequested(t *testing.T) {
	c := fake(t, func(r *http.Request) string {
		if r.URL.Path != "/api/v2/article/1" || r.URL.Query().Get("format") != "markdown" {
			t.Fatal(r.URL)
		}
		return `{"code":0,"data":{"article":{"oId":"1","articleContent":"<p>blocked</p>"}}}`
	})
	for _, flag := range []string{"--raw", "--comments"} {
		if out, err := run(c, "", "article", "view", "1", flag); err == nil || out != "" {
			t.Fatal(flag, out, err)
		}
	}
}

func TestReplyRequiresArticleID(t *testing.T) {
	c := fake(t, func(r *http.Request) string {
		if r.Method != "GET" || r.URL.Path != "/api/v2/comment/2" {
			t.Fatal(r.Method, r.URL)
		}
		return `{"code":0,"data":{"comment":{"oId":"2"}}}`
	})
	if _, err := run(c, "", "comment", "reply", "2", "-b", "hello"); err == nil {
		t.Fatal("missing article ID")
	}
}

func TestPartialUploadStopsPublication(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.png")
	if err := os.WriteFile(file, []byte("\x89PNG\r\n\x1a\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{`{"errFiles":["a.png"],"succMap":{}}`, `{"errFiles":[],"succMap":{"other.png":"https://cdn.example/a"}}`} {
		c := fake(t, func(r *http.Request) string {
			if r.URL.Path != "/upload/editor" {
				t.Fatal(r.URL)
			}
			return `{"code":0,"data":` + data + "}"
		})
		if _, err := run(c, "", "comment", "create", "1", "--image", file); err == nil {
			t.Fatal("missing upload accepted")
		}
	}
}

func TestExplicitHTML(t *testing.T) {
	c := fake(t, func(r *http.Request) string {
		if r.Method == "POST" {
			if payload(t, r)["commentContentType"] != "html" {
				t.Fatal("wrong format")
			}
			return `{"code":0,"data":"2"}`
		}
		if r.URL.Query().Get("format") != "html" {
			t.Fatal("wrong read-back format")
		}
		return strings.ReplaceAll(parent, "原文", "<p><strong>内容</strong></p>")
	})
	if _, err := run(c, "", "comment", "create", "1", "--html", "-b", "<b>内容</b>"); err != nil {
		t.Fatal(err)
	}
}

func TestAuthAndBadInput(t *testing.T) {
	c := fake(t, func(r *http.Request) string {
		if r.URL.Path != "/api/v2/user" {
			t.Fatal(r.URL)
		}
		return `{"code":0,"data":{"user":{"userName":"tester","userEmail":"hidden"}}}`
	})
	if out, err := run(c, "", "auth", "status", "--json"); err != nil || strings.TrimSpace(out) != `{"user":"tester"}` {
		t.Fatal(out, err)
	}
	for _, args := range [][]string{{"article", "view", "1", "--page", "0"}, {"article", "view", "1", "--raw", "--comments"}, {"comment", "edit", "2", "-F", "-", "-b", "x"}, {"article", "create", "-b", "x"}, {"comment2", "create", "2", "-b", " "}} {
		if _, err := run(c, "", args...); err == nil {
			t.Fatal(args)
		}
	}
	c.token = ""
	if _, err := run(c, "", "auth", "status"); err == nil {
		t.Fatal("missing token accepted")
	}
}

func TestSiteSelection(t *testing.T) {
	for _, tc := range []struct {
		host string
		args []string
	}{
		{"ld246.com", []string{"auth", "status"}},
		{"liuyun.io", []string{"--site", "liuyun", "auth", "status"}},
		{"ld246.com", []string{"comment", "view", "2"}},
		{"liuyun.io", []string{"comment", "view", "2", "--site", "liuyun"}},
		{"liuyun.io", []string{"comment", "view", "https://liuyun.io/article/1#2"}},
		{"ld246.com", []string{"comment", "view", "https://ld246.com/article/1#2", "--site", "ld246"}},
	} {
		calls := 0
		c := fake(t, func(r *http.Request) string {
			calls++
			if r.URL.Host != tc.host {
				t.Fatal(tc.args, r.URL)
			}
			if r.URL.Path == "/api/v2/user" {
				return `{"code":0,"data":{"user":{"userName":"tester"}}}`
			}
			if r.URL.RequestURI() != "/api/v2/comment/2?format=markdown" {
				t.Fatal(r.URL)
			}
			return parent
		})
		if _, err := run(c, "", tc.args...); err != nil || calls != 1 {
			t.Fatal(tc.args, err, calls)
		}
	}
}

func TestRejectInvalidSiteBeforeCredentials(t *testing.T) {
	c := fake(t, func(*http.Request) string { t.Fatal("unexpected request"); return "" })
	for _, args := range [][]string{
		{"--site", "ld246", "comment", "create", "https://liuyun.io/article/1", "-b", "x"},
		{"comment", "edit", "https://ld246.com/article/1#2", "-b", "x", "--site", "liuyun"},
		{"--site", "unknown", "auth", "status"},
		{"article", "view", "1", "--site="},
		{"article", "view", "https://liuyun.io.example/article/1"},
		{"article", "view", "https://liuyun.io@ld246.com/article/1"},
		{"article", "view", "http://liuyun.io/article/1"},
		{"article", "view", "https://liuyun.io:8443/article/1"},
	} {
		if _, err := runWithTokens(c, func(string) string { t.Fatal("requested token", args); return "" }, "", args...); err == nil {
			t.Fatal(args)
		}
	}
}

func TestMissingTokenDoesNotSwitchSites(t *testing.T) {
	c := fake(t, func(*http.Request) string { t.Fatal("unexpected request"); return "" })
	for host, key := range map[string]string{"liuyun.io": "LIUYUN_TOKEN", "ld246.com": "LD_TOKEN"} {
		_, err := runWithTokens(c, func(name string) string {
			if name != key {
				t.Fatal("wrong credential", name)
			}
			return ""
		}, "", "comment", "create", "https://"+host+"/article/1", "-b", "x")
		if err == nil || !strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "提交结果未确认") {
			t.Fatal(err)
		}
	}
}

func TestLiuyunWriteAndVerify(t *testing.T) {
	for _, tc := range []struct {
		args []string
		link string
	}{
		{[]string{"--site", "liuyun", "article", "create", "--title", "Title", "--tags", "tag", "-b", "body"}, "/article/1"},
		{[]string{"comment2", "create", "https://liuyun.io/article/1#2", "-b", "body"}, "/article/1/comment/2#comment2-3"},
	} {
		writes := 0
		c := fake(t, func(r *http.Request) string {
			if r.URL.Host != "liuyun.io" {
				t.Fatal(r.URL)
			}
			if r.Method == "POST" {
				writes++
			}
			switch r.URL.Path {
			case "/api/v2/comment/2":
				return parent
			case "/api/v2/comment2":
				return `{"code":0,"data":"3"}`
			case "/api/v2/comment2/3":
				return `{"code":0,"data":{"comment2":{"oId":"3","commentOnArticleId":"1","comment2OnCmtId":"2","comment2Content":"body"}}}`
			case "/api/v2/article":
				return `{"code":0,"data":"1"}`
			case "/api/v2/article/1":
				return `{"code":0,"data":{"format":"markdown","article":{"oId":"1","articleTitle":"Title","articleContent":"body"}}}`
			}
			t.Fatal(r.URL)
			return ""
		})
		out, err := run(c, "", tc.args...)
		if err != nil || writes != 1 || !strings.Contains(out, "https://liuyun.io"+tc.link) {
			t.Fatal(out, err, writes)
		}
	}
}

func TestLiuyunTokenRedaction(t *testing.T) {
	c := fake(t, func(*http.Request) string { return `{"code":1,"msg":"invalid ly-secret"}` })
	if _, err := run(c, "", "auth", "status", "--site", "liuyun"); err == nil || !strings.Contains(err.Error(), "invalid ***") || strings.Contains(err.Error(), "ly-secret") {
		t.Fatal(err)
	}
}
