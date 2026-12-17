package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func attachmentFixture(t *testing.T, name, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMixedAttachments(t *testing.T) {
	const png = "\x89PNG\r\n\x1a\n"
	zip := attachmentFixture(t, "示例 [1].zip", "zip-data")
	img := attachmentFixture(t, "a.png", png)
	rar := attachmentFixture(t, "b.rar", "rar-data")
	for host, target := range map[string]string{"ld246.com": "1", "liuyun.io": "https://liuyun.io/article/1"} {
		t.Run(host, func(t *testing.T) {
			reads, writes := 0, 0
			const want = "正文\n\n[示例 \\[1\\].zip](https://cdn.example/z)\n\n![a.png](https://cdn.example/i)\n\n[b.rar](https://cdn.example/r)"
			c := fake(t, func(r *http.Request) string {
				if r.URL.Host == "cdn.example" {
					reads++
					return map[string]string{"/z": "zip-data", "/i": png, "/r": "rar-data"}[r.URL.Path]
				}
				if r.URL.Host != host {
					t.Fatal(r.URL)
				}
				switch r.URL.Path {
				case "/upload/editor":
					if err := r.ParseMultipartForm(1024); err != nil {
						t.Fatal(err)
					}
					parts := r.MultipartForm.File["file[]"]
					if len(parts) != 3 || parts[0].Filename != "示例_1.zip" || parts[1].Filename != "a.png" || parts[2].Filename != "b.rar" {
						t.Fatal(parts)
					}
					return `{"code":0,"data":{"succMap":{"b.rar":"https://cdn.example/r","示例_1.zip":"https://cdn.example/z","a.png":"https://cdn.example/i"}}}`
				case "/api/v2/comment":
					writes++
					if reads != 3 || payload(t, r)["commentContent"] != want {
						t.Fatal("unexpected body or unverified attachments")
					}
					return `{"code":0,"data":"3"}`
				case "/api/v2/comment/3":
					body, _ := json.Marshal(want)
					return `{"code":0,"data":{"comment":{"oId":"3","commentOnArticleId":"1","commentContent":` + string(body) + `}}}`
				}
				t.Fatal(r.URL)
				return ""
			})
			_, err := run(c, "正文", "comment", "create", target, "-F", "-", "--file", zip, "--image", img, "--file", rar)
			if err != nil || reads != 6 || writes != 1 {
				t.Fatal(err, reads, writes)
			}
		})
	}
}

func TestStandaloneFileAndFailedVerification(t *testing.T) {
	zip := attachmentFixture(t, "log.zip", "source")
	data := "source"
	c := fake(t, func(r *http.Request) string {
		switch r.URL.Path {
		case "/upload/editor":
			return `{"code":0,"data":{"succMap":{"log.zip":"https://cdn.example/z"}}}`
		case "/z":
			return data
		}
		t.Fatal("unexpected publication", r.URL)
		return ""
	})
	out, err := run(c, "", "upload", "--file", zip)
	if err != nil || strings.TrimSpace(out) != "[log.zip](https://cdn.example/z)" {
		t.Fatal(out, err)
	}
	data = "broken"
	if _, err = run(c, "", "article", "create", "--file", zip, "--title", "test", "--tags", "tag"); err == nil || !strings.Contains(err.Error(), "附件验证失败") {
		t.Fatal(err)
	}
}

func TestAttachmentGuards(t *testing.T) {
	zip := attachmentFixture(t, "a b.zip", "data")
	c := fake(t, func(r *http.Request) string { t.Fatal("unexpected request", r.URL); return "" })
	for _, args := range [][]string{
		{"comment", "reply", "1", "--html", "--file", zip},
		{"comment2", "create", "1", "--file", zip},
		{"comment", "create", "1", "--image", zip},
		{"article", "create", "--title", "test", "--tags", "tag", "--file", zip, "--file", attachmentFixture(t, "a_b.zip", "other")},
		{"upload", "--file", attachmentFixture(t, "empty.zip", "")},
		{"upload"},
	} {
		if _, err := run(c, "", args...); err == nil {
			t.Fatal(args)
		}
	}
}
