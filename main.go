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
	if err := root(newClient(), lookupToken).Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func root(c *client, tokenFor func(string) string) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{Use: "ld246", Version: version, Short: "链滴和流云命令行工具，默认使用 Markdown", SilenceUsage: true, SilenceErrors: true}
	cmd.CompletionOptions.DisableDefaultCmd = true
	cmd.PersistentFlags().BoolVar(&asJSON, "json", false, "输出精简 JSON")
	var siteName string
	var t target
	cmd.PersistentFlags().StringVar(&siteName, "site", "ld246", "站点 ld246 或 liuyun，完整链接自动识别")
	// 在读取令牌、上传附件或提交前，先用目标链接确定唯一站点。
	prepare := func(kind string) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, args []string) error {
			t = target{}
			if kind != "" {
				var err error
				t, err = parseTarget(kind, args[0])
				if err != nil {
					return err
				}
			}
			name := siteName
			if t.site != "" {
				if cmd.Flags().Changed("site") && name != t.site {
					return errors.New("--site 与链接站点不一致")
				}
				name = t.site
			}
			selected, ok := sites[name]
			if !ok {
				return errors.New("--site 仅支持 ld246 或 liuyun")
			}
			c.site = selected
			c.token = tokenFor(selected.tokenEnv)
			if c.token == "" {
				return fmt.Errorf("请设置 %s 环境变量", selected.tokenEnv)
			}
			return nil
		}
	}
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
	auth.AddCommand(&cobra.Command{Use: "status", Args: cobra.NoArgs, PreRunE: prepare(""), Short: "检查所选站点的令牌和当前账号", RunE: func(cmd *cobra.Command, args []string) error {
		name, err := c.user()
		if err != nil {
			return err
		}
		return printResult(cmd.OutOrStdout(), map[string]string{"user": name}, c.site.origin+" 已登录 @"+name)
	}})
	cmd.AddCommand(auth)
	var output string
	download := &cobra.Command{Use: "download URL", Short: "下载链滴或流云附件，不覆盖已有文件", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		u, site := attachmentURL(args[0])
		if u == nil {
			return errors.New("请提供链滴或流云的 HTTPS 附件链接")
		}
		if cmd.Flags().Changed("site") && siteName != site {
			return errors.New("--site 与附件站点不一致")
		}
		dest := output
		if dest == "" {
			dest = downloadName(u)
		}
		file, err := c.download(u, dest, maxDownload)
		if err != nil {
			return err
		}
		return printResult(cmd.OutOrStdout(), file, file.Path)
	}}
	download.Flags().StringVarP(&output, "output", "o", "", "保存路径，默认使用链接中的文件名")
	cmd.AddCommand(download)
	var uploadFiles []string
	upload := &cobra.Command{Use: "upload [IMAGE...] [--file FILE]", Short: "上传并检查图片和文件", PreRunE: prepare(""), RunE: func(cmd *cobra.Command, args []string) error {
		var inputs []attachment
		for _, path := range args {
			inputs = append(inputs, attachment{path: path, image: true})
		}
		for _, path := range uploadFiles {
			inputs = append(inputs, attachment{path: path})
		}
		if len(inputs) == 0 {
			return errors.New("请提供图片路径或使用 --file 指定文件")
		}
		files, err := c.upload(inputs)
		if err != nil {
			return err
		}
		lines := []string{}
		for _, file := range files {
			lines = append(lines, file.markdown())
		}
		return printResult(cmd.OutOrStdout(), files, strings.Join(lines, "\n"))
	}}
	upload.Flags().StringArrayVar(&uploadFiles, "file", nil, "上传文件并生成下载链接，可重复")
	cmd.AddCommand(upload)
	for _, k := range []struct{ kind, name, parent string }{{"article", "帖子", ""}, {"comment", "回帖", "article"}, {"comment2", "楼中楼评论", "comment"}} {
		group := &cobra.Command{Use: k.kind, Short: k.name}
		cmd.AddCommand(group)
		var opt viewOptions
		var downloadDir string
		view := &cobra.Command{Use: "view ID|URL", Short: "查看" + k.name, Args: cobra.ExactArgs(1), PreRunE: prepare(k.kind), RunE: func(cmd *cobra.Command, args []string) error {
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
			i, err := c.read(k.kind, t, opt)
			if err != nil {
				return err
			}
			if downloadDir != "" {
				i.Downloads, err = c.downloadAll(i, opt.html, downloadDir)
				if err != nil {
					return err
				}
				if !asJSON {
					fmt.Fprintf(cmd.ErrOrStderr(), "已下载 %d 个附件\n", len(i.Downloads))
					for _, file := range i.Downloads {
						fmt.Fprintln(cmd.ErrOrStderr(), file.Path)
					}
				}
			}
			if opt.raw {
				_, err = io.WriteString(cmd.OutOrStdout(), i.Body)
				return err
			}
			return printResult(cmd.OutOrStdout(), i, i.text(""))
		}}
		view.Flags().StringVar(&downloadDir, "download-dir", "", "保存正文及已读取讨论中的附件")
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
			input := k.kind
			use := action + " ID|URL"
			if action == "create" {
				input = k.parent
				use = strings.TrimSpace(action + " " + strings.ToUpper(k.parent))
				if k.parent != "" {
					use += "_ID|URL"
				}
			}
			count := 1
			if input == "" {
				count = 0
			}
			desc := map[string]string{"create": "发表", "edit": "编辑自己的", "reply": "回复指定"}[action]
			sub := &cobra.Command{Use: use, Short: desc + k.name, Args: cobra.ExactArgs(count), PreRunE: prepare(input), RunE: func(cmd *cobra.Command, args []string) error {
				res, err := c.write(k.kind, action, t, w, cmd.InOrStdin())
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
				f.Func("image", "插入本地图片 `FILE`，可重复", func(path string) error {
					w.attachments = append(w.attachments, attachment{path: path, image: true})
					return nil
				})
				f.Func("file", "附加本地文件 `FILE` 的下载链接，可重复", func(path string) error {
					w.attachments = append(w.attachments, attachment{path: path})
					return nil
				})
				sub.MarkFlagsMutuallyExclusive("html", "file")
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
