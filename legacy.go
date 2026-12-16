package main

import (
	"errors"
	"strings"
)

// 仅在旧版没有单条查询路由时使用。已知帖子 ID 时先核对所属关系。
func (c *client) legacyRead(kind string, t target, opt viewOptions) (item, error) {
	var found item
	if t.article != "" {
		for p := 1; ; p++ {
			page, err := c.article(t.article, viewOptions{page: p, html: true, comments: true})
			if err != nil {
				return item{}, err
			}
			for _, cm := range page.Children {
				if t.comment != "" && cm.ID != t.comment {
					continue
				}
				if kind == "comment" {
					found = cm
					break
				}
				for _, child := range cm.Children {
					if child.ID == t.child {
						found = child
						break
					}
				}
				if found.ID != "" {
					break
				}
			}
			if found.ID != "" || p >= page.Pages {
				break
			}
		}
		if found.ID == "" || found.Article != t.article {
			return item{}, errors.New("未找到该链接对应的可见内容")
		}
		found.Format = "html"
		found.Children = nil
		if opt.html {
			return found, nil
		}
		if kind == "comment2" {
			if opt.raw {
				return item{}, errors.New("评论 Markdown 原文需要新版链滴接口")
			}
			return found, nil
		}
	} else if opt.html || kind == "comment2" {
		return item{}, errors.New("当前服务端需要提供完整链接")
	}
	b, typ, err := c.request("GET", "/comment/raw/"+t.comment, "", nil)
	if err != nil {
		return item{}, err
	}
	if !strings.HasPrefix(typ, "text/plain") {
		return item{}, errors.New("链滴未返回回帖原文")
	}
	found.ID = t.comment
	found.Format = "markdown"
	found.Body = string(b)
	return found, nil
}
