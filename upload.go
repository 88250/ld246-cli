package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type attachment struct {
	path  string
	image bool
}

type uploadedFile struct {
	image  bool
	digest [sha256.Size]byte
	key    string
	Name   string `json:"name"`
	URL    string `json:"url"`
}

func (f uploadedFile) markdown() string {
	alt := strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]").Replace(f.Name)
	link := "[" + alt + "](" + f.URL + ")"
	if f.image {
		return "!" + link
	}
	return link
}

// 两站按清理后的文件名返回 succMap，正文保留本地文件名。
func uploadName(name string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' {
			return '_'
		}
		if strings.ContainsRune("\\/:*?\"'<>|@~[]()!`&{}=#%$", r) {
			return -1
		}
		return r
	}, name)
}

func (c *client) upload(paths []attachment) ([]uploadedFile, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	files := make([]uploadedFile, len(paths))
	seen := map[string]bool{}
	for n, input := range paths {
		name := filepath.Base(input.path)
		key := uploadName(name)
		if key == "" || seen[key] || strings.ContainsAny(name, "\r\n") {
			return nil, fmt.Errorf("文件名重复或无效 %q", name)
		}
		seen[key] = true
		f, err := os.Open(input.path)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(f, 32<<20+1))
		f.Close()
		if err != nil {
			return nil, err
		}
		if len(data) > 32<<20 || buf.Len()+len(data) > 64<<20 {
			return nil, errors.New("附件过大，请分批上传")
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("附件为空 %q", name)
		}
		if input.image && !strings.HasPrefix(http.DetectContentType(data), "image/") {
			return nil, fmt.Errorf("无法识别图片 %q", name)
		}
		part, err := w.CreateFormFile("file[]", key)
		if err != nil {
			return nil, err
		}
		if _, err = part.Write(data); err != nil {
			return nil, err
		}
		files[n] = uploadedFile{Name: name, key: key, image: input.image}
		if !input.image {
			files[n].digest = sha256.Sum256(data)
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	b, err := c.request("POST", "/upload/editor", w.FormDataContentType(), &buf)
	if err != nil {
		return nil, err
	}
	var data struct {
		ErrFiles []string
		SuccMap  map[string]string
	}
	if err = c.decode(b, &data); err != nil {
		return nil, err
	}
	if len(data.ErrFiles) > 0 {
		return nil, fmt.Errorf("附件上传失败 %v", data.ErrFiles)
	}
	for n, f := range files {
		addr := data.SuccMap[f.key]
		u, err := url.Parse(addr)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(addr, "\r\n ()") {
			return nil, fmt.Errorf("未获得 %s 的有效附件地址", f.Name)
		}
		files[n].URL = addr
	}
	return files, c.checkFiles(files)
}

func (c *client) checkFiles(files []uploadedFile) error {
	for _, file := range files {
		req, err := http.NewRequest("GET", file.URL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", "SiYuan-Coding-Agent")
		// 附件请求独立构造，不携带站点令牌。
		res, err := c.http.Do(req)
		if err != nil {
			return fmt.Errorf("无法读取附件 %s", file.Name)
		}
		valid := false
		if res.StatusCode == http.StatusOK {
			if file.image {
				sample, err := io.ReadAll(io.LimitReader(res.Body, 512))
				valid = err == nil && strings.HasPrefix(http.DetectContentType(sample), "image/")
			} else {
				hash := sha256.New()
				n, err := io.Copy(hash, io.LimitReader(res.Body, 32<<20+1))
				valid = err == nil && n <= 32<<20 && bytes.Equal(hash.Sum(nil), file.digest[:])
			}
		}
		res.Body.Close()
		if !valid {
			return fmt.Errorf("附件验证失败 %s", file.Name)
		}
	}
	return nil
}
