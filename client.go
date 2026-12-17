package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type site struct {
	origin, tokenEnv string
}

var sites = map[string]site{
	"ld246":  {"https://ld246.com", "LD_TOKEN"},
	"liuyun": {"https://liuyun.io", "LIUYUN_TOKEN"},
}

const v2 = "/api/v2/"
const maxResponse = 16 << 20

type client struct {
	site  site
	http  *http.Client
	token string
	delay time.Duration
}

func lookupToken(name string) string {
	token := os.Getenv(name)
	if token == "" {
		token = savedToken(name)
	}
	return strings.TrimSpace(token)
}

func newClient() *client {
	return &client{http: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, delay: 300 * time.Millisecond}
}

type apiError struct {
	code    int
	message string
}

func (e *apiError) Error() string { return fmt.Sprintf("API 错误 %d %s", e.code, e.message) }

func (c *client) request(method, path, contentType string, body io.Reader) ([]byte, error) {
	if c.token == "" {
		return nil, fmt.Errorf("请设置 %s 环境变量", c.site.tokenEnv)
	}
	req, err := http.NewRequest(method, c.site.origin+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "SiYuan-Coding-Agent")
	req.Header.Set("Authorization", "token "+c.token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("%s %s %s 返回 HTTP %d", c.site.origin, method, path, res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if len(b) > maxResponse {
		return nil, errors.New("API 响应过大")
	}
	return b, err
}

func (c *client) api(method, path string, in, out any) error {
	var body io.Reader
	var typ string
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
		typ = "application/json; charset=utf-8"
	}
	b, err := c.request(method, v2+path, typ, body)
	if err != nil {
		return err
	}
	return c.decode(b, out)
}

func (c *client) decode(b []byte, out any) error {
	var env struct {
		Code *int
		Msg  string
		Data json.RawMessage
	}
	if json.Unmarshal(b, &env) != nil || env.Code == nil {
		return errors.New("站点未返回有效的 API JSON 数据，请检查登录状态或网络")
	}
	if *env.Code != 0 {
		return &apiError{*env.Code, strings.ReplaceAll(env.Msg, c.token, "***")}
	}
	if out != nil {
		if len(env.Data) == 0 || string(env.Data) == "null" {
			return errors.New("API 响应缺少 data")
		}
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("API 数据格式不匹配 %w", err)
		}
	}
	return nil
}

func (c *client) user() (string, error) {
	var result struct{ User struct{ UserName string } }
	if err := c.api("GET", "user", nil, &result); err != nil {
		return "", err
	}
	if result.User.UserName == "" {
		return "", errors.New("未找到登录用户")
	}
	return result.User.UserName, nil
}
