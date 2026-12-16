package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

var version = "dev"

func main() {
	if err := root(newClient()).Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func root(c *client) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{Use: "ld246", Version: version, Short: "链滴命令行工具，默认使用 Markdown", SilenceUsage: true, SilenceErrors: true}
	cmd.CompletionOptions.DisableDefaultCmd = true
	cmd.PersistentFlags().BoolVar(&asJSON, "json", false, "输出精简 JSON")
	printResult := func(out io.Writer, obj any, line string) error {
		if asJSON {
			enc := json.NewEncoder(out)
			enc.SetEscapeHTML(false)
			return enc.Encode(obj)
		}
		_, err := fmt.Fprintln(out, line)
		return err
	}
	auth := &cobra.Command{Use: "auth", Short: "登录信息"}
	auth.AddCommand(&cobra.Command{Use: "status", Args: cobra.NoArgs, Short: "检查 LD_TOKEN 和当前账号", RunE: func(cmd *cobra.Command, args []string) error {
		name, err := c.user()
		if err != nil {
			return err
		}
		return printResult(cmd.OutOrStdout(), map[string]string{"user": name}, "已登录 @"+name)
	}})
	cmd.AddCommand(auth)
	cmd.AddCommand(&cobra.Command{Use: "upload FILE...", Short: "上传并检查图片", Args: cobra.MinimumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		images, err := c.upload(args)
		if err != nil {
			return err
		}
		lines := []string{}
		for _, img := range images {
			lines = append(lines, img.markdown())
		}
		return printResult(cmd.OutOrStdout(), images, strings.Join(lines, "\n"))
	}})
	for _, k := range []struct{ kind, name, parent string }{{"article", "帖子", ""}, {"comment", "回帖", "ARTICLE"}, {"comment2", "楼中楼评论", "COMMENT"}} {
		group := &cobra.Command{Use: k.kind, Short: k.name}
		cmd.AddCommand(group)
		var opt viewOptions
		view := &cobra.Command{Use: "view ID|URL", Short: "查看" + k.name, Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
			if opt.page < 1 {
				return errors.New("页码必须为正整数")
			}
			if opt.raw && asJSON {
				return errors.New("--raw 和 --json 不能同时使用")
			}
			opt.comments = opt.comments || opt.all || cmd.Flags().Changed("page")
			if opt.raw && opt.comments {
				return errors.New("--raw 仅输出单篇正文")
			}
			t, err := parseTarget(k.kind, args[0])
			if err != nil {
				return err
			}
			i, err := c.read(k.kind, t, opt)
			if err != nil {
				return err
			}
			if opt.raw {
				_, err = io.WriteString(cmd.OutOrStdout(), i.Body)
				return err
			}
			return printResult(cmd.OutOrStdout(), i, i.text(""))
		}}
		view.Flags().BoolVar(&opt.html, "html", false, "读取 HTML，默认读取 Markdown")
		view.Flags().BoolVar(&opt.raw, "raw", false, "仅输出正文")
		opt.page = 1
		if k.kind == "article" {
			view.Flags().BoolVar(&opt.comments, "comments", false, "包含回帖和评论")
			view.Flags().IntVar(&opt.page, "page", 1, "查看指定页的讨论")
			view.Flags().BoolVar(&opt.all, "all", false, "读取全部讨论")
			view.MarkFlagsMutuallyExclusive("page", "all")
		}
		group.AddCommand(view)
		for _, action := range []string{"create", "edit", "reply"} {
			if action == "reply" && k.kind != "comment" {
				continue
			}
			var w writeOptions
			use := action + " ID|URL"
			if action == "create" {
				use = strings.TrimSpace(action + " " + k.parent)
				if k.parent != "" {
					use += "_ID|URL"
				}
			}
			count := 1
			if use == "create" {
				count = 0
			}
			desc := map[string]string{"create": "发表", "edit": "编辑自己的", "reply": "回复指定"}[action]
			sub := &cobra.Command{Use: use, Short: desc + k.name, Args: cobra.ExactArgs(count), RunE: func(cmd *cobra.Command, args []string) error {
				res, err := c.write(k.kind, action, args, w, cmd.InOrStdin())
				if err != nil {
					return err
				}
				return printResult(cmd.OutOrStdout(), res, "已验证 "+res.ID+"\n"+res.URL)
			}}
			f := sub.Flags()
			f.StringVarP(&w.body, "body", "b", "", "正文")
			f.StringVarP(&w.file, "body-file", "F", "", "UTF-8 正文文件，- 表示标准输入")
			f.BoolVar(&w.html, "html", false, "输入为 HTML，默认使用 Markdown")
			sub.MarkFlagsMutuallyExclusive("body", "body-file")
			if k.kind != "comment2" {
				f.StringArrayVar(&w.images, "image", nil, "附加本地图片，可重复")
				sub.MarkFlagsMutuallyExclusive("html", "image")
			}
			if k.kind == "article" {
				f.StringVar(&w.title, "title", "", "帖子标题")
				f.StringVar(&w.tags, "tags", "", "逗号分隔的标签")
			}
			group.AddCommand(sub)
		}
	}
	return cmd
}

func (i item) text(indent string) string {
	var b strings.Builder
	if i.Title != "" {
		fmt.Fprintf(&b, "%s  %s\n", i.Title, i.Tags)
	}
	fmt.Fprintf(&b, "%s%s", indent, i.ID)
	if i.Author != "" {
		fmt.Fprintf(&b, " @%s", i.Author)
	}
	if i.Time != "" {
		fmt.Fprintf(&b, " %s", i.Time)
	}
	if i.ReplyTo != "" {
		fmt.Fprintf(&b, " → %s", i.ReplyTo)
	}
	if i.Format == "html" {
		b.WriteString(" [HTML]")
	}
	if i.Pages > 0 {
		fmt.Fprintf(&b, " 第 %d/%d 页", i.Page, i.Pages)
	}
	b.WriteString("\n" + indent + strings.ReplaceAll(strings.TrimSpace(i.Body), "\n", "\n"+indent))
	for _, child := range i.Children {
		b.WriteString("\n\n" + child.text(indent+"  "))
	}
	return b.String()
}
