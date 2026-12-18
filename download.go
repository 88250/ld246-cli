package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	renderer "github.com/yuin/goldmark/renderer/html"
	"golang.org/x/net/html"
)

const maxDownload = 64 << 20
const maxBatch = 512 << 20

type downloadResult struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

func attachmentURL(raw string) (*url.URL, string) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || strings.ContainsAny(u.Path, "\\\x00") || path.Clean(u.Path) != u.Path {
		return nil, ""
	}
	u.Fragment = ""
	u.Host = strings.ToLower(u.Host)
	prefix := "/file/"
	var site string
	switch u.Host {
	case "b3logfile.com", "assets.b3logfile.com":
		site = "ld246"
	case "assets.liuyun.io":
		site = "liuyun"
	case "ld246.com", "liuyun.io":
		site = strings.SplitN(u.Host, ".", 2)[0]
		prefix = "/upload/file/"
	default:
		return nil, ""
	}
	if !strings.HasPrefix(u.Path, prefix) {
		return nil, ""
	}
	return u, site
}

// 只在内存里解析链接，不展示渲染结果。保留 Markdown 中的原生图片和视频标签。
var attachmentMarkdown = goldmark.New(goldmark.WithExtensions(extension.Linkify), goldmark.WithRendererOptions(renderer.WithUnsafe()))

func attachmentLinks(root item, asHTML bool) ([]*url.URL, error) {
	var links []*url.URL
	seen := map[string]bool{}
	var visit func(item) error
	visit = func(it item) error {
		var src io.Reader = strings.NewReader(it.Body)
		if !asHTML {
			var buf bytes.Buffer
			if err := attachmentMarkdown.Convert([]byte(it.Body), &buf); err != nil {
				return err
			}
			src = &buf
		}
		z := html.NewTokenizer(src)
		depth := 0
		for {
			kind := z.Next()
			if kind == html.ErrorToken {
				if z.Err() != io.EOF {
					return z.Err()
				}
				break
			}
			if kind != html.StartTagToken && kind != html.SelfClosingTagToken && kind != html.EndTagToken {
				continue
			}
			tag := z.Token()
			if tag.Data == "pre" || tag.Data == "code" {
				if kind == html.StartTagToken {
					depth++
				} else if kind == html.EndTagToken && depth > 0 {
					depth--
				}
				continue
			}
			if depth != 0 || kind == html.EndTagToken {
				continue
			}
			switch tag.Data {
			case "a", "img", "audio", "video", "source":
			default:
				continue
			}
			for _, attr := range tag.Attr {
				if attr.Key != "href" && attr.Key != "src" && attr.Key != "data-src" {
					continue
				}
				u, _ := attachmentURL(attr.Val)
				if u == nil || seen[u.String()] {
					continue
				}
				if len(links) >= 100 {
					return errors.New("附件超过 100 个，请分页下载")
				}
				seen[u.String()] = true
				links = append(links, u)
			}
		}
		for _, child := range it.Children {
			if err := visit(child); err != nil {
				return err
			}
		}
		return nil
	}
	err := visit(root)
	return links, err
}

func downloadName(u *url.URL) string {
	name := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, path.Base(u.Path))
	name = strings.Trim(name, ". ")
	if name == "" || !filepath.IsLocal(name) {
		return "attachment"
	}
	return name
}

func createDownload(dest string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return nil, err
	}
	ext := filepath.Ext(dest)
	for i := 0; i < 10000; i++ {
		candidate := dest
		if i > 0 {
			candidate = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(dest, ext), i, ext)
		}
		f, err := os.OpenFile(candidate, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if !errors.Is(err, os.ErrExist) {
			return f, err
		}
	}
	return nil, errors.New("同名文件过多")
}

func (c *client) download(u *url.URL, dest string, limit int64) (downloadResult, error) {
	var result downloadResult
	// 附件请求不使用 API 客户端的认证头，也不跟随重定向。
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return result, err
	}
	req.Header.Set("User-Agent", "SiYuan-Coding-Agent")
	res, err := c.http.Do(req)
	if err != nil {
		return result, fmt.Errorf("下载 %s 失败，请检查网络", downloadName(u))
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return result, fmt.Errorf("下载 %s 返回 HTTP %d", downloadName(u), res.StatusCode)
	}
	if res.ContentLength > limit {
		return result, errors.New("附件超出下载大小限制")
	}
	body := bufio.NewReader(res.Body)
	sample, peekErr := body.Peek(512)
	if peekErr != nil && peekErr != io.EOF {
		return result, fmt.Errorf("读取 %s 失败：%w", downloadName(u), peekErr)
	}
	if len(sample) == 0 || strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "text/html") || strings.HasPrefix(http.DetectContentType(sample), "text/html") {
		return result, fmt.Errorf("%s 返回空文件或 HTML 页面", downloadName(u))
	}
	f, err := createDownload(dest)
	if err != nil {
		return result, err
	}
	n, err := io.Copy(f, io.LimitReader(body, limit+1))
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil && res.ContentLength > 0 && n != res.ContentLength {
		err = io.ErrUnexpectedEOF
	}
	if n > limit {
		err = errors.New("附件超出下载大小限制")
	}
	if err != nil {
		return result, errors.Join(err, os.Remove(f.Name()))
	}
	return downloadResult{Path: f.Name(), Bytes: n}, nil
}

func (c *client) downloadAll(i item, asHTML bool, dir string) ([]downloadResult, error) {
	links, err := attachmentLinks(i, asHTML)
	if err != nil {
		return nil, err
	}
	var results []downloadResult
	remaining := int64(maxBatch)
	for _, u := range links {
		file, err := c.download(u, filepath.Join(dir, downloadName(u)), min(remaining, maxDownload))
		if err != nil {
			return results, fmt.Errorf("已保存 %d 个附件，下载 %s 失败：%w", len(results), downloadName(u), err)
		}
		remaining -= file.Bytes
		results = append(results, file)
	}
	return results, nil
}
