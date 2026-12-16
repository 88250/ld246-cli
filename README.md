# ld246

链滴命令行工具。默认用 Markdown 读写帖子、回帖和楼中楼评论，支持直接粘贴链滴链接。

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

## 登录

通过环境变量 `LD_TOKEN` 提供链滴令牌，不要将令牌写进命令参数、脚本或仓库。Windows 依次读取进程、用户和系统环境变量。

```sh
ld246 auth status
ld246 --help
ld246 comment reply --help
```

## 阅读

```sh
ld246 article view 1663073488381 --comments
ld246 article view 1663073488381 --all --json
ld246 article view 1663073488381 --page 1
ld246 article view 1663073488381 --raw
ld246 comment view "https://ld246.com/article/1663073488381/comment/1664804353295#comments"
ld246 comment view 1664804353295 --html
ld246 comment2 view <评论ID>
```

`--raw` 只输出正文，`--html` 选择 HTML，`--json` 输出精简的结构化数据。`--comments` 包含第一页讨论，`--page` 指定页码，`--all` 读取全部讨论。单条链接会校验 ID 和所属关系，含有 `#` 或 `?` 的链接建议加引号。

## 发表与编辑

以下命令会直接写入链滴。只在确认目标且获得授权后执行，先将尖括号占位符替换为对应的数字 ID 或链接。

```sh
ld246 article create --title "标题" --tags "思源笔记,使用技巧" -F post.md
ld246 article edit <帖子ID> -F revised.md
ld246 comment create <帖子ID> -b "回复帖子"
ld246 comment reply <回帖ID> -F reply.md --image screenshot.png
ld246 comment edit <回帖ID> -F revised.md
ld246 comment2 create <回帖ID> -b "在这条回帖下评论"
ld246 comment2 edit <评论ID> -b "修改评论"
ld246 upload screenshot.png another.png
```

- `comment reply` 生成一条引用目标回帖的新回帖。`comment2 create` 生成回帖下的楼中楼评论，服务端将换行转为空格，支持的排版有限
- `-b` 传入正文，`-F` 读取 UTF-8 文件，`-F -` 读取标准输入。只有显式加 `--html` 时才以 HTML 提交
- 发帖、回帖及相应编辑命令可以重复指定 `--image`。图片按参数顺序附在 Markdown 正文后。上传前检查文件名和格式，单张最多 32 MiB，总计最多 64 MiB。上传后和发表后各检查一次图片，不向图片地址发送令牌
- 编辑会替换整个正文。帖子未指定标题、标签时沿用原值，已关闭回帖的帖子暂不支持编辑。编辑回帖保留原可见性
- 成功后输出 ID 和链接。附加 `--json` 可获得 `id`、`url` 和 `verified`。Markdown 校验正文，HTML 校验渲染文本和链接。退出码非零时查看错误提示
- 创建只提交一次。异步入库或审核可能导致暂时无法读取。提交结果未确认时先按返回的 ID 或原帖链接检查，避免重复发送。图片可能已上传成功

## 服务端兼容

完整功能需要链滴 V2 接口支持以下约定。

| 路由 | 用途 |
| --- | --- |
| `GET /api/v2/article/{id}?format=markdown&p=1` | 返回 `data.format` 和 Markdown 形式的帖子、回帖及评论。原有 HTML 格式仍可用 |
| `GET /api/v2/comment/{id}`、`GET /api/v2/comment2/{id}` | 返回 `data.comment` 或 `data.comment2`，包含所属 ID，默认 Markdown，可选 `format=html` |
| `POST /api/v2/article`、`POST /api/v2/comment`、`POST /api/v2/comment2` | `code=0` 时 `data` 为字符串 ID |
| `PUT /api/v2/article/{id}`、`PUT /api/v2/comment/{id}`、`PUT /api/v2/comment2/{id}` | 编辑自己的内容，成功后按 ID 回读 |

旧版可读取帖子和回帖，缺少原文时普通查看会标记 HTML，`--raw` 不会把 HTML 网页当成 Markdown。旧版回复请传完整回帖链接。旧接口创建回帖不返回 ID 时，命令会提示结果未确认，此时回帖可能已经发出。楼中楼评论的写入需要新版服务端。

## 验证

```sh
go test ./...
go vet ./...
```

测试使用模拟 HTTP 响应，不读取真实令牌，不向链滴发帖。

## 发布

推送形如 `v1.2.3` 的正式版本标签时，[GitHub Actions](https://github.com/88250/ld246-cli/actions/workflows/release.yml) 会先运行测试和静态检查，再构建六个安装包并发布到 GitHub Releases。手动运行工作流可以验证构建并下载产物，不会创建 Release。
