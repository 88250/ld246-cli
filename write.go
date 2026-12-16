package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
)

type writeOptions struct {
	body, file, title, tags string
	html                    bool
	images                  []string
}
type receipt struct {
	ID       string `json:"id"`
	URL      string `json:"url"`
	Verified bool   `json:"verified"`
}

func (w writeOptions) content(stdin io.Reader) (string, error) {
	body := w.body
	if w.file != "" {
		if w.file != "-" {
			f, err := os.Open(w.file)
			if err != nil {
				return "", err
			}
			defer f.Close()
			stdin = f
		}
		b, err := io.ReadAll(io.LimitReader(stdin, 1<<20+1))
		if err != nil {
			return "", err
		}
		if len(b) > 1<<20 {
			return "", errors.New("正文文件过大")
		}
		body = string(b)
	}
	if !utf8.ValidString(body) {
		return "", errors.New("请使用 UTF-8 正文")
	}
	body = strings.ReplaceAll(strings.TrimPrefix(body, "\uFEFF"), "\r\n", "\n")
	if strings.TrimSpace(body) == "" && len(w.images) == 0 {
		return "", errors.New("请用 -b、-F 或 --image 提供内容")
	}
	return body, nil
}

func (c *client) write(kind, action string, args []string, w writeOptions, stdin io.Reader) (receipt, error) {
	var res receipt
	body, err := w.content(stdin)
	if err != nil {
		return res, err
	}
	editing := action == "edit"
	var t target
	if len(args) > 0 {
		input := kind
		if action == "create" {
			input = map[string]string{"comment": "article", "comment2": "comment"}[kind]
		}
		t, err = parseTarget(input, args[0])
		if err != nil {
			return res, err
		}
	}
	req := map[string]any{}
	path := kind
	method := "POST"
	var replyTo string
	if editing {
		method = "PUT"
		res.ID = map[string]string{"article": t.article, "comment": t.comment, "comment2": t.child}[kind]
		path += "/" + res.ID
	}
	switch kind {
	case "article":
		if editing {
			var old struct{ Article articleData }
			if err = c.api("GET", "article/update/"+t.article, nil, &old); err != nil {
				return res, err
			}
			a := old.Article
			if a.OID != t.article {
				return res, errors.New("编辑目标不一致")
			}
			if a.ArticleCommentable != nil && !*a.ArticleCommentable {
				return res, errors.New("该帖已关闭回帖，现有编辑接口会重新开启，已取消编辑")
			}
			if w.title == "" {
				w.title = a.ArticleTitle
			}
			if w.tags == "" {
				w.tags = a.ArticleTags
			}
			req["articleType"] = a.ArticleType
			req["articleRewardContent"] = a.ArticleRewardContent
			req["articleRewardPoint"] = a.ArticleRewardPoint
			req["articleQnAOfferPoint"] = a.ArticleQnAOfferPoint
		}
		if strings.TrimSpace(w.title) == "" || !editing && strings.TrimSpace(w.tags) == "" {
			return res, errors.New("发帖需要 --title 和 --tags")
		}
		req["articleTitle"] = w.title
		req["articleTags"] = w.tags
	case "comment":
		if action == "reply" {
			original, err := c.read("comment", t, viewOptions{})
			if err != nil {
				return res, err
			}
			if original.Article == "" {
				return res, errors.New("当前服务端需要完整回帖链接才能定位帖子")
			}
			t.article = original.Article
			replyTo = t.comment
			req["commentOriginalCommentId"] = replyTo
		}
		if !editing {
			req["articleId"] = t.article
		}
	case "comment2":
		if !editing {
			parent, err := c.read("comment", t, viewOptions{})
			if err != nil {
				return res, err
			}
			if parent.Article == "" || parent.Format == "html" {
				return res, errors.New("楼中楼评论需要新版链滴接口")
			}
			t.article = parent.Article
			req["commentId"] = t.comment
		}
	}
	if editing && kind != "article" {
		old, err := c.read(kind, t, viewOptions{})
		if err != nil {
			return res, err
		}
		if old.Article == "" {
			return res, errors.New("当前服务端需要完整链接才能编辑")
		}
		t.article = old.Article
		replyTo = old.ReplyTo
		if kind == "comment2" {
			t.comment = old.Parent
		}
	}
	var images []imageFile
	if len(w.images) > 0 {
		images, err = c.upload(w.images)
		if err != nil {
			return res, err
		}
		for _, img := range images {
			body = strings.TrimRight(body, "\n") + "\n\n" + img.markdown()
		}
		body = strings.TrimLeft(body, "\n")
	}
	format := "markdown"
	if w.html {
		format = "html"
	}
	req[kind+"Content"] = body
	req[kind+"ContentType"] = format
	var out any
	if !editing {
		out = &res.ID
	}
	// 只提交一次。请求超时、缺少 ID 或异步写入延迟时禁止自动重发。
	if err = c.api(method, path, req, out); err != nil {
		var apiErr *apiError
		if errors.As(err, &apiErr) {
			return res, err
		}
		return res, fmt.Errorf("提交结果未确认，请先检查目标，勿重复发送。%w", err)
	}
	if !digits.MatchString(res.ID) {
		return res, errors.New("未返回有效 ID，请检查发布结果，勿重复发送")
	}
	switch kind {
	case "article":
		t.article = res.ID
	case "comment":
		t.comment = res.ID
	case "comment2":
		t.child = res.ID
	}
	for n := 0; n < 5; n++ {
		if n > 0 {
			time.Sleep(c.delay << (n - 1))
		}
		var got item
		got, err = c.read(kind, t, viewOptions{page: 1, html: w.html, raw: true})
		if err != nil {
			var apiErr *apiError
			if errors.As(err, &apiErr) && apiErr.code == 1 {
				continue
			}
			break
		}
		res.URL = got.link()
		if got.ReplyTo != replyTo || !matches(got.Body, body, kind, w.html) {
			err = errors.New("回读正文或回复对象不一致")
			continue
		}
		if kind == "article" && got.Title != w.title {
			err = errors.New("回读标题不一致")
			break
		}
		err = c.checkImages(images)
		if err == nil {
			res.Verified = true
			return res, nil
		}
		break
	}
	return res, fmt.Errorf("已提交，ID %s %s，尚未验证，请勿重发。%w", res.ID, res.URL, err)
}

func matches(got, want, kind string, asHTML bool) bool {
	if asHTML {
		a, b := htmlText(got), htmlText(want)
		return a != "" && a == b
	}
	if kind == "comment2" {
		want = strings.ReplaceAll(want, "\n", " ")
	}
	return strings.TrimSpace(strings.ReplaceAll(got, "\r\n", "\n")) == strings.TrimSpace(want)
}

func htmlText(s string) string {
	var buf strings.Builder
	tokens := html.NewTokenizer(strings.NewReader(s))
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			return strings.Join(strings.Fields(buf.String()), " ")
		case html.TextToken:
			buf.Write(tokens.Text())
		case html.StartTagToken, html.SelfClosingTagToken:
			token := tokens.Token()
			switch token.Data {
			case "p", "div", "br", "li", "pre":
				buf.WriteByte(' ')
			case "img", "a":
				for _, attr := range token.Attr {
					if attr.Key == "src" || attr.Key == "href" {
						buf.WriteString(attr.Val)
					}
				}
			}
		}
	}
}
