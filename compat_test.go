package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyLink(t *testing.T) {
	c := &client{token: "test-secret", http: &http.Client{}}
	c.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		res := &http.Response{StatusCode: 200, Header: make(http.Header)}
		var body string
		switch r.URL.Path {
		case "/api/v2/comment/2":
			res.StatusCode = 404
		case "/api/v2/article/1":
			body = `{"code":0,"data":{"article":{"oId":"1","articleComments":[{"oId":"2","commentOnArticleId":"1","commentContent":"<b>测试</b>"}]}}}`
		case "/comment/raw/2":
			res.Header.Set("Content-Type", "text/plain; charset=utf-8")
			body = "**测试**"
		default:
			t.Fatal(r.URL)
		}
		res.Body = io.NopCloser(strings.NewReader(body))
		return res, nil
	})
	out, err := run(c, "", "comment", "view", origin+"/article/1/comment/2#comments", "--raw")
	if err != nil || out != "**测试**" {
		t.Fatal(out, err)
	}
	if _, err = run(c, "", "comment", "reply", "2", "-b", "hello"); err == nil {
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
