<p align="center">
  <img src="internal/assets/icon.png" width="128" height="128" alt="GoWrite icon">
</p>

<h1 align="center">GoWrite</h1>

<p align="center">一款轻量、本地优先的跨平台纯 Go 小说创作软件。</p>

<p align="center"><img src="docs/screenshot.png" width="900" alt="GoWrite 写作工作台：左侧卷章目录、居中正文浮卡与右侧角色状态/伏笔联动卡片"></p>

GoWrite 完全使用 Go 语言编写，基于 [MyGo](https://github.com/egoist/mygo) 纯 Go GPU 原生界面自绘（无 WebView、无 Electron、无 Node.js）。所有小说正文、角色档案、世界观设定、伏笔与时间线均以纯文本 Markdown + YAML 保存在本地目录中。

> **当前状态：** 早期积极开发中。GoWrite 支持 macOS（Apple Silicon / Intel）与 Windows 10/11，可从 [Releases](https://github.com/gzp233/goWrite/releases) 下载安装包，或从源码构建运行；内置 GitHub Releases 自动检查与更新能力。

## 核心特性

- **Local-First 本地优先**：以 Markdown + YAML 作为唯一真相源，`.cache/index.db` 与 `.cache/ai-cache/` 均为本地缓存，不污染稿件仓库或云同步目录。
- **三栏可调工作台与双主题**：最左侧为图标导航栏，左侧边栏以「世界观设定 / 所有角色 / 所有伏笔 / 卷章目录」四文件夹树状浏览（默认仅展开卷章目录），两侧栏支持拖拽调宽并记住宽度；内置日间「暖灰卡纸（Warm Stone）」与夜间「暮夜浮卡（Dark Layered）」双主题及「专注模式」。
- **纯净写作区与章内查找替换**：正文工具栏聚焦写作必需项（首行缩进、正文字体、字号 14–26 号、章节状态、历史、保存、查找替换），正文区仅展示章节标题与 `mygo/ui/richtext` 所见即所得正文；支持 `⌘F` 唤起章内查找与批量替换（实时高亮、上下跳转及单次可撤销全部替换）。
- **不改 ID 的目录调序与历史副本**：通过 `book.yaml` 维护卷章顺序，右键章节支持「移动到第 X 章前 / 后」而不改动文件与稳定 ID；支持手动保存、关闭章节/窗口自动保存及可配置间隔（秒）的定时自动保存，仅正文发生变动时保留历史副本（默认上限 10 份，gzip 压缩存储）。
- **右侧「辅助 / 摘要 / 检查」三 Tab 联动**：
  - **辅助**：展示本章关联角色状态（按章节严格过滤，不误报未来章节状态）、未回收伏笔、时间锚点，以及支持 `@` 自动提示与蓝字高亮的 AI 助手（输出自动持久化缓存到当前章节）。
  - **摘要**：支持一键「生成摘要与状态」、Markdown 排版预览与编辑，并将 AI 识别到的角色状态变化一键追加到 `state_log`。
  - **检查**：支持「单章 / 多章」单选（多章可配置最近 N 章摘要，默认 5 章）与可选额外检查要求，自动按作用域结合启用规则及内置角色状态/伏笔/时间线/世界观逻辑，逐条输出检查结果与修改建议（不改写整章）；单章与多章结果分别独立缓存在本地。
- **统一「规则管理」模块**：将文风规范与避坑雷点统一为「章内规则」和「跨章规则」，默认只读预览、点击「编辑」修改，支持从外部素材文本 AI 提炼规则并自动划分作用域、跨书复制与全局模板库（自动兼容迁移旧版 `style_guide.yaml` 与 `taboos.yaml`）。
- **多书管理与设定百科**：内置小说管理（新建、编辑信息、分卷、安全归档、彻底删除）、卷章大纲以及默认只读 + 大尺寸弹窗编辑的角色档案、世界观设定、伏笔追踪表与时间线视图；角色与世界观支持 AI 生成与扩写；除正文外所有输入框统一采用菜单字体与固定 `16px` 字号。
- **纯 Go 中文全文检索**：基于 `modernc.org/sqlite` FTS5 + 中文 Bigram 预分词，零 CGO 支持 2 字人名与关键词秒级检索（`⌘K`）。
- **云端增量同步与防丢稿**：支持 S3 / 阿里云 OSS / 腾讯云 COS / Cloudflare R2 三方增量同步，双端冲突自动落盘 `.conflict-` 冲突副本，绝不覆盖本地稿件。
- **密钥隔离与自动更新**：AI API Key 与 OSS 密钥仅通过应用内「系统配置」页面保存至系统用户配置目录（如 macOS `~/Library/Application Support/GoWrite/config.yaml`），不进入 Git 仓库或云同步工作区；内置 GitHub Releases Ed25519 验签下载与安装重启。

## 环境要求

- Go 1.27.5 或更高版本（纯 Go 构建，无需 C 编译器 / CGO）

## 构建与运行

```sh
go run ./cmd/app                              # 从源码启动应用
go tool mygo build                            # 打包当前平台安装包（输出至 build/）
go test -race ./...                           # 运行全量单元测试与竞态检查
```

交叉打包其他平台（macOS `.app` / `.dmg` 与 Windows NSIS 安装包）：

```sh
go tool mygo build -platform darwin/arm64,darwin/amd64,windows/amd64
```

## 云同步设置

在「系统配置」中为每个工作区选一个独立前缀，同一工作区的设备使用相同的前缀。可使用字母、数字、连字符、下划线和斜杠。升级后，旧版存储桶根目录的稿件会保留在原位置。如需继续使用旧云端稿件，请先把它们复制到新前缀下，再执行同步。

在 Amazon S3 和腾讯云 COS 的官方端点，GoWrite 会在同步时将本地已删除、云端版本未变的稿件备份到工作区前缀下的 `.trash/`，再从原位置删除。对 R2、OSS 和其他兼容端点，同步删除会报告原对象已保留，可在确认备份后通过存储服务管理对象。

## 版本发布

已支持自动安装的 GoWrite 版本会在更新包下载并通过验签后弹出确认。点击「安装并重启」后，GoWrite 会先处理未保存的稿件，再安装并重新打开。也可以选择「稍后」，在本次使用期间从系统配置继续安装。

首次发布前，请在 GitHub Actions 中配置 Ed25519 密钥对。仓库变量 `GOWRITE_RELEASE_PUBLIC_KEY` 使用 Base64 编码的 SPKI DER 公钥，仓库密钥 `GOWRITE_RELEASE_SIGNING_KEY` 使用对应的 PEM 私钥。已安装的客户端使用构建时固定的公钥验签。首次升级到有验签能力的版本时，请手动下载安装包。

安装包由 GitHub Actions 自动构建并发布至 [GitHub Releases](https://github.com/gzp233/goWrite/releases)，同时包含 macOS（`arm64` / `amd64` `.dmg`）与 Windows（`amd64` 安装包与便携压缩包）：

1. 在 `CHANGELOG.md` 的 `## Unreleased` 下补充本版本更新说明并提交。
2. 运行 `./scripts/bump.sh <version>`（或 `patch` / `minor` / `major`），脚本会同步更新 `mygo.json`、`internal/updater/updater.go` 中的版本号与 `CHANGELOG.md`，并创建提交与 `v<version>` 标签。
3. 推送 `main` 分支与标签（`git push origin main && git push origin v<version>`）后，[Release 工作流](.github/workflows/release.yml) 会自动编译打包 macOS 与 Windows 安装包、为 SHA-256 清单签名并发布 Release。

## 目录结构

| 路径 | 说明 |
|---|---|
| `cmd/app/` | 应用入口、用户目录配置加载、窗口与系统图标初始化 |
| `internal/assets/` | 嵌入应用图标资源（`icon.png`） |
| `internal/config/` | 配置模型、用户配置目录自动读写与边界归一化 |
| `internal/theme/` | Warm Stone / Dark Layered 配色 Token 与主题字体适配 |
| `internal/model/` | Book、Chapter、Character（含 `state_log`）、Foreshadowing、Timeline、Rule（章内/跨章）领域模型 |
| `internal/store/` | Markdown + YAML 原子读写、gzip 历史副本、本地 AI 检查/辅助缓存、全局规则模板、SQLite FTS5 中文 Bigram 索引、`fsnotify` 监听与导出 |
| `internal/editor/` | `mygo/ui/richtext` 桥接、章内查找替换与 Diff 工具 |
| `internal/ai/` | DeepSeek SSE、`agy` CLI 管道、非 RAG 多章上下文拼装与统一检查/规则提炼 Prompt |
| `internal/netpolicy/` | 更新检查与下载 URL 安全校验策略 |
| `internal/sync/` | S3 / OSS / COS / R2 SigV4 客户端与三方增量同步冲突保护引擎 |
| `internal/updater/` | GitHub Releases 版本检查、Ed25519 验签下载与安装重启 |
| `internal/ui/` | 三栏分层卡片主界面、右侧三 Tab 栏、规则管理、大纲/设定详情与大尺寸编辑弹窗 |

## 许可证

GoWrite 基于 [MIT License](LICENSE) 开源。

本项目使用了以下开源组件：

| 组件 | 说明 | 许可证 |
|---|---|---|
| [MyGo](https://github.com/egoist/mygo) | 纯 Go 跨平台 GPU 原生桌面 UI 框架 | [MIT](https://github.com/egoist/mygo/blob/main/LICENSE) |
| [modernc.org/sqlite](https://gitlab.com/cznic/sqlite) | 纯 Go 无 CGO SQLite 引擎 | BSD-3-Clause |
| [fsnotify](https://github.com/fsnotify/fsnotify) | 跨平台文件系统事件监听 | BSD-3-Clause |
| [yaml.v3](https://gopkg.in/yaml.v3) | Go YAML 编解码库 | MIT / Apache-2.0 |
