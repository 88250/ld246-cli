package main

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var digits = regexp.MustCompile(`^[0-9]+$`)
var pathRE = regexp.MustCompile(`^/article/([0-9]+)(?:/comment/([0-9]+))?/?$`)

type target struct{ article, comment, child string }

func parseTarget(kind, s string) (target, error) {
	var t target
	if digits.MatchString(s) {
		switch kind {
		case "article":
			t.article = s
		case "comment":
			t.comment = s
		case "comment2":
			t.child = s
		}
		return t, nil
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host != "ld246.com" || u.User != nil {
		return t, errors.New("请输入数字 ID 或 https://ld246.com 的完整链接")
	}
	match := pathRE.FindStringSubmatch(u.Path)
	if match == nil {
		return t, errors.New("无法识别链滴链接")
	}
	t.article, t.comment = match[1], match[2]
	if digits.MatchString(u.Fragment) {
		if t.comment != "" && t.comment != u.Fragment {
			return t, errors.New("链接中的回帖 ID 不一致")
		}
		t.comment = u.Fragment
	} else if strings.HasPrefix(u.Fragment, "comment2-") {
		t.child = strings.TrimPrefix(u.Fragment, "comment2-")
		if !digits.MatchString(t.child) {
			return t, errors.New("无效的评论 ID")
		}
	} else if u.Fragment != "" && u.Fragment != "comments" {
		return t, errors.New("无法识别链接锚点")
	}
	if kind == "comment" && (t.comment == "" || t.child != "") || kind == "comment2" && t.child == "" || kind == "article" && (t.comment != "" || t.child != "") {
		return t, fmt.Errorf("链接与 %s 操作的目标类型不一致", kind)
	}
	return t, nil
}

type item struct {
	ID       string `json:"id"`
	Article  string `json:"articleId,omitempty"`
	Parent   string `json:"commentId,omitempty"`
	ReplyTo  string `json:"replyTo,omitempty"`
	Title    string `json:"title,omitempty"`
	Tags     string `json:"tags,omitempty"`
	Author   string `json:"author,omitempty"`
	Time     string `json:"time,omitempty"`
	Format   string `json:"format,omitempty"`
	Body     string `json:"body"`
	Page     int    `json:"page,omitempty"`
	Pages    int    `json:"pages,omitempty"`
	Children []item `json:"comments,omitempty"`
}

func (i item) link() string {
	if i.Article == "" {
		return origin + "/article/" + i.ID
	}
	base := origin + "/article/" + i.Article + "/comment/"
	if i.Parent != "" {
		return base + i.Parent + "#comment2-" + i.ID
	}
	return base + i.ID + "#comments"
}

type articleData struct {
	OID, ArticleTitle, ArticleTags, ArticleAuthorName, ArticleCreateTimeStr, ArticleContent string
	ArticleType, ArticleRewardPoint, ArticleQnAOfferPoint                                   int
	ArticleRewardContent                                                                    string
	ArticleCommentable                                                                      *bool
	ArticleComments                                                                         []commentData
}
type commentData struct {
	OID, CommentOnArticleId, CommentOriginalCommentId, CommentAuthorName, CommentCreateTimeStr, CommentContent string
	CommentComment2s                                                                                           []childData
}
type childData struct {
	OID, CommentOnArticleId, Comment2OnCmtId, Comment2AuthorName, Comment2CreateTimeStr, Comment2Content string
}

func (d childData) item() item {
	return item{ID: d.OID, Article: d.CommentOnArticleId, Parent: d.Comment2OnCmtId, Author: d.Comment2AuthorName, Time: d.Comment2CreateTimeStr, Body: d.Comment2Content}
}
func (d commentData) item() item {
	i := item{ID: d.OID, Article: d.CommentOnArticleId, ReplyTo: d.CommentOriginalCommentId, Author: d.CommentAuthorName, Time: d.CommentCreateTimeStr, Body: d.CommentContent}
	for _, child := range d.CommentComment2s {
		v := child.item()
		v.Article = i.Article
		i.Children = append(i.Children, v)
	}
	return i
}

type viewOptions struct {
	html, comments, all, raw bool
	page                     int
}

func (c *client) article(id string, opt viewOptions) (item, error) {
	var result item
	format := "markdown"
	if opt.html {
		format = "html"
	}
	for p := opt.page; ; p++ {
		var data struct {
			Article    articleData
			Format     string
			Pagination struct{ PaginationPageCount int }
		}
		if err := c.api("GET", fmt.Sprintf("article/%s?p=%d&format=%s", id, p, format), nil, &data); err != nil {
			return item{}, err
		}
		a := data.Article
		if a.OID != id {
			return item{}, errors.New("返回的帖子 ID 不一致")
		}
		if p == opt.page {
			result = item{ID: id, Title: a.ArticleTitle, Author: a.ArticleAuthorName, Time: a.ArticleCreateTimeStr, Tags: a.ArticleTags, Body: a.ArticleContent, Format: format}
			if !opt.html && data.Format != "markdown" {
				// 兼容旧版链滴，原文地址有时会返回 HTML 验证页。
				result.Format = "html"
				if !opt.comments {
					b, typ, err := c.request("GET", "/article/raw/"+id, "", nil)
					if err == nil && strings.HasPrefix(typ, "text/plain") {
						result.Body = string(b)
						result.Format = "markdown"
					}
				}
				if opt.raw && result.Format != "markdown" {
					return item{}, errors.New("未能获取 Markdown 原文，服务端可能尚未更新")
				}
			}
			if opt.comments {
				result.Page = p
				result.Pages = data.Pagination.PaginationPageCount
			}
		}
		if !opt.comments {
			break
		}
		for _, cm := range a.ArticleComments {
			v := cm.item()
			result.Children = append(result.Children, v)
		}
		if !opt.all || p >= result.Pages {
			break
		}
	}
	return result, nil
}

func (c *client) read(kind string, t target, opt viewOptions) (item, error) {
	if kind == "article" {
		return c.article(t.article, opt)
	}
	var result struct {
		Comment  commentData
		Comment2 childData
	}
	id := t.comment
	if kind == "comment2" {
		id = t.child
	}
	format := "markdown"
	if opt.html {
		format = "html"
	}
	err := c.api("GET", kind+"/"+id+"?format="+format, nil, &result)
	if err != nil {
		var e *httpError
		if errors.As(err, &e) && e.status == 404 {
			return c.legacyRead(kind, t, opt)
		}
		return item{}, err
	}
	i := result.Comment.item()
	if kind == "comment2" {
		i = result.Comment2.item()
	}
	if i.ID != id || !digits.MatchString(i.Article) || t.article != "" && i.Article != t.article || kind == "comment2" && (!digits.MatchString(i.Parent) || t.comment != "" && i.Parent != t.comment) {
		return item{}, errors.New("返回的 ID 或所属帖子、回帖与目标不一致")
	}
	i.Format = format
	return i, nil
}
