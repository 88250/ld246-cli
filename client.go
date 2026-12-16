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

const origin = "https://ld246.com"
const v2 = "/api/v2/"
const maxResponse = 16 << 20

type client struct {
	http  *http.Client
	token string
	delay time.Duration
}

func newClient() *client {
	token := os.Getenv("LD_TOKEN")
	if token == "" {
		token = savedToken()
	}
	return &client{http: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, token: strings.TrimSpace(token), delay: 300 * time.Millisecond}
}

type httpError struct {
	method, path string
	status       int
}

func (e *httpError) Error() string {
	return fmt.Sprintf("链滴 %s %s 返回 HTTP %d", e.method, e.path, e.status)
}

type apiError struct {
	code    int
	message string
}

func (e *apiError) Error() string { return fmt.Sprintf("链滴 API 错误 %d %s", e.code, e.message) }

func (c *client) request(method, path, contentType string, body io.Reader) ([]byte, string, error) {
	if c.token == "" {
		return nil, "", errors.New("请设置 LD_TOKEN 环境变量")
	}
	req, err := http.NewRequest(method, origin+path, body)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "SiYuan-Coding-Agent")
	req.Header.Set("Authorization", "token "+c.token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, "", &httpError{method, path, res.StatusCode}
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if len(b) > maxResponse {
		return nil, "", errors.New("链滴响应过大")
	}
	return b, res.Header.Get("Content-Type"), err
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
	b, _, err := c.request(method, v2+path, typ, body)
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
		return errors.New("链滴未返回有效的 API JSON 数据，请检查登录状态或网络")
	}
	if *env.Code != 0 {
		return &apiError{*env.Code, strings.ReplaceAll(env.Msg, c.token, "***")}
	}
	if out != nil {
		if len(env.Data) == 0 || string(env.Data) == "null" {
			return errors.New("链滴响应缺少 data")
		}
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("链滴数据格式不匹配 %w", err)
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
