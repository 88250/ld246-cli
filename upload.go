package main

import (
	"bytes"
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

type imageFile struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

func (f imageFile) markdown() string {
	alt := strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]").Replace(f.Name)
	return "![" + alt + "](" + f.URL + ")"
}

func (c *client) upload(paths []string) ([]imageFile, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	files := make([]imageFile, len(paths))
	seen := map[string]bool{}
	for n, path := range paths {
		name := filepath.Base(path)
		if seen[name] || strings.ContainsAny(name, "\r\n") {
			return nil, fmt.Errorf("文件名重复或无效 %q", name)
		}
		seen[name] = true
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(f, 32<<20+1))
		f.Close()
		if err != nil {
			return nil, err
		}
		if len(data) > 32<<20 || buf.Len()+len(data) > 64<<20 {
			return nil, errors.New("图片过大，请分批上传")
		}
		if !strings.HasPrefix(http.DetectContentType(data), "image/") {
			return nil, fmt.Errorf("无法识别图片 %q", name)
		}
		part, err := w.CreateFormFile("file[]", name)
		if err != nil {
			return nil, err
		}
		if _, err = part.Write(data); err != nil {
			return nil, err
		}
		files[n].Name = name
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	b, _, err := c.request("POST", "/upload/editor", w.FormDataContentType(), &buf)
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
		return nil, fmt.Errorf("图片上传失败 %v", data.ErrFiles)
	}
	for n, f := range files {
		addr := data.SuccMap[f.Name]
		u, err := url.Parse(addr)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(addr, "\r\n ()") {
			return nil, fmt.Errorf("未获得 %s 的有效图片地址", f.Name)
		}
		files[n].URL = addr
	}
	return files, c.checkImages(files)
}

func (c *client) checkImages(files []imageFile) error {
	for _, file := range files {
		req, err := http.NewRequest("GET", file.URL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", "SiYuan-Coding-Agent")
		// 图片请求独立构造，不携带链滴令牌。
		res, err := c.http.Do(req)
		if err != nil {
			return fmt.Errorf("无法读取图片 %s", file.Name)
		}
		sample, err := io.ReadAll(io.LimitReader(res.Body, 512))
		res.Body.Close()
		if err != nil || res.StatusCode != 200 || !strings.HasPrefix(http.DetectContentType(sample), "image/") {
			return fmt.Errorf("图片验证失败 %s", file.Name)
		}
	}
	return nil
}
