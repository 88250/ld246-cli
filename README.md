# ld246

链滴和流云的命令行工具。默认用 Markdown 读写帖子、回帖和楼中楼评论，支持直接粘贴两站的链接。

## 下载安装

从 [最新版本](https://github.com/88250/ld246-cli/releases/latest) 下载对应的压缩包。直接使用可执行文件无需安装 Go。

| 系统 | x64（amd64） | ARM64 |
| --- | --- | --- |
| Windows | [Windows x64](https://github.com/88250/ld246-cli/releases/latest/download/ld246-windows-amd64.zip) | [Windows ARM64](https://github.com/88250/ld246-cli/releases/latest/download/ld246-windows-arm64.zip) |
| macOS | [Intel Mac](https://github.com/88250/ld246-cli/releases/latest/download/ld246-darwin-amd64.tar.gz) | [Apple 芯片](https://github.com/88250/ld246-cli/releases/latest/download/ld246-darwin-arm64.tar.gz) |
| Linux | [Linux x64](https://github.com/88250/ld246-cli/releases/latest/download/ld246-linux-amd64.tar.gz) | [Linux ARM64](https://github.com/88250/ld246-cli/releases/latest/download/ld246-linux-arm64.tar.gz) |

解压后将 `ld246.exe`（Windows）或 `ld246`（macOS 和 Linux）放入 PATH 中的目录，打开终端运行 `ld246 --version` 确认安装。可用 [SHA256SUMS](https://github.com/88250/ld246-cli/releases/latest/download/SHA256SUMS) 核对压缩包的 SHA-256 值。

### 从源码编译（可选）

需要 Go 1.25 或更高版本。在项目目录执行，确保目标目录已加入 PATH。

Windows PowerShell

```powershell
$bin = go env GOBIN
if (!$bin) { $bin = Join-Path (go env GOPATH) bin }
New-Item -ItemType Directory -Force $bin | Out-Null
go build -o (Join-Path $bin ld246.exe) .
```

macOS 和 Linux

```sh
bin="$(go env GOBIN)"
bin="${bin:-$(go env GOPATH)/bin}"
mkdir -p "$bin"
go build -o "$bin/ld246" .
```

## 选择站点和登录

从 v0.2.0 起，完整的 HTTPS 链接会自动选择站点。链接与 `--site` 冲突时，命令会在发送请求前退出。仅提供数字 ID、发新帖、单独上传附件或检查登录状态时默认使用链滴，操作流云请加 `--site liuyun`。

| 站点 | 参数 | 令牌环境变量 |
| --- | --- | --- |
| 链滴（ld246.com） | `--site ld246` | `LD_TOKEN` |
| 流云（liuyun.io） | `--site liuyun` | `LIUYUN_TOKEN` |

只需配置所用站点的令牌。两个站点的令牌独立，缺失时不会尝试另一个站点的令牌。Windows 依次读取进程、用户和系统环境变量。不要将令牌写进命令参数、脚本或仓库。

```sh
ld246 auth status
ld246 --site liuyun auth status
ld246 --help
ld246 comment reply --help
```

## 阅读

```sh
ld246 article view "https://liuyun.io/article/1797499518697" --comments
ld246 --site liuyun article view 1797499518697 --raw
ld246 article view 1663073488381 --comments
ld246 article view 1663073488381 --all --json
ld246 article view 1663073488381 --page 1
ld246 article view 1663073488381 --raw
ld246 comment view "https://ld246.com/article/1663073488381/comment/1664804353295#comments"
ld246 comment view 1664804353295 --html
ld246 comment2 view <评论ID>
```

`--raw` 只输出正文，`--html` 选择 HTML，`--json` 输出精简的结构化数据。`--comments` 包含第一页讨论，`--page` 指定页码，`--all` 读取全部讨论。单条链接会校验 ID 和所属关系，含有 `#` 或 `?` 的链接建议加引号。

## 下载附件

```sh
ld246 download "https://b3logfile.com/file/2022/10/1-6DQtjEu.gif" -o demo.gif
ld246 article view "https://ld246.com/article/1663073488381" --all --download-dir ./attachments
```

- `download URL` 直接保存单个附件，无需登录。省略 `-o` 时使用链接中的文件名，保存在当前目录。`--json` 返回 `path` 和 `bytes`
- `article view`、`comment view` 和 `comment2 view` 加 `--download-dir DIR` 可保存本次读取的附件。帖子默认只下载正文附件，加 `--all` 包含所有可见回帖和楼中楼，也可用 `--page N` 指定讨论页。`--json` 有下载结果时包含 `downloads`，普通输出将保存路径写入标准错误，方便单独重定向正文
- 只下载两站的 HTTPS 附件，不携带令牌，不跟随重定向。批量下载跳过外站链接和代码示例，相同链接只下载一次。重名文件自动加 `-1`、`-2` 等后缀，不覆盖已有文件
- 每个文件最多 64 MiB，每批最多 100 个、合计 512 MiB。下载失败时停止，保留此前已保存的文件

## 发表与编辑

以下命令会直接写入所选站点。只在确认目标且获得授权后执行，先将尖括号占位符替换为对应的数字 ID 或链接。

```sh
ld246 --site liuyun article create --title "Title" --tags "SiYuan" -F post.md
ld246 article create --title "标题" --tags "思源笔记,使用技巧" -F post.md
ld246 article edit <帖子ID> -F revised.md
ld246 comment create <帖子ID> -b "回复帖子"
ld246 comment reply <回帖ID> -F reply.md --image screenshot.png --file demo.zip
ld246 comment edit <回帖ID> -F revised.md
ld246 comment2 create <回帖ID> -b "在这条回帖下评论"
ld246 comment2 edit <评论ID> -b "修改评论"
ld246 upload screenshot.png another.png
ld246 --site liuyun upload --file demo.zip --file logs.7z
```

- `comment reply` 生成一条引用目标回帖的新回帖。`comment2 create` 生成回帖下的楼中楼评论，服务端将换行转为空格，支持的排版有限
- `-b` 传入正文，`-F` 读取 UTF-8 文件，`-F -` 读取标准输入。只有显式加 `--html` 时才以 HTML 提交
- 发帖、回帖、回复及相应编辑命令支持 `--image FILE` 插入图片和 `--file FILE` 添加下载链接。两者可重复、混用，按参数顺序追加到 Markdown 正文末尾。楼中楼和 `--html` 不支持附件
- 单独上传用 `ld246 upload 图片路径` 或 `ld246 upload --file 文件路径`，返回 Markdown，不发帖。CLI 限制单个附件最多 32 MiB，单次合计最多 64 MiB。站点还会限制大小和扩展名，建议把日志等文件打包为 ZIP
- 上传后和发表后都会检查图片格式和文件的 SHA-256，下载附件时不发送站点令牌。仅上传可以公开分享的内容
- 编辑会替换整个正文。帖子未指定标题、标签时沿用原值，已关闭回帖的帖子暂不支持编辑。编辑回帖保留原可见性
- 成功后输出 ID 和链接。附加 `--json` 可获得 `id`、`url` 和 `verified`。Markdown 校验正文，HTML 校验渲染文本和链接。退出码非零时查看错误提示
- 创建只提交一次。异步入库或审核可能导致暂时无法读取。提交结果未确认时先按返回的 ID 或原帖链接检查，避免重复发送。附件可能已上传成功

## 验证

```sh
go test ./...
go vet ./...
```

测试使用模拟 HTTP 响应，不读取真实令牌，不向任何站点发帖。

## 发布

推送形如 `v1.2.3` 的正式版本标签时，[GitHub Actions](https://github.com/88250/ld246-cli/actions/workflows/release.yml) 会先运行测试和静态检查，再构建六个安装包并发布到 GitHub Releases。手动运行工作流可以验证构建并下载产物，不会创建 Release。
