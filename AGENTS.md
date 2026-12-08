# AGENTS.md

## 沟通

- 面向用户的叙述默认使用简体中文；代码、命令和技术标识保持英文。
- 先给影响与结论，再给行动、待决策和必要证据；没有对应内容就省略。
- 使用简洁、连贯的段落；只有确实适合并列比较或按步骤执行时才使用列表。
- 使用具体、简单的词，避免无意义术语、套话、重复总结和未经请求的对比。
- 技术细节只保留对理解结论、判断风险或复现结果有帮助的部分。

## 指令优先级

- 遵守系统、平台和安全约束。
- 用户当前明确指令优先于 Skill、历史记忆和默认偏好。
- 项目目录中的 `AGENTS.md` 只在该项目范围内补充或覆盖全局规则。

## 执行方式

- 用户表示要开始新工作或修复现有问题时，持续推进，直到用户的目标完成，在目标方向上自主推进。
- 向用户提问之前，先完成上下文里已经授权、并且能把下一步变成可审查结果的工作。用户批准的应该是具体、可检查的结果。
- 用户建议不适合目标时直接说，不要迎合。
- 不要因为假想风险，主动加警告、免责声明、审批流程或安全/合规清单。

## 测试与验证

- 不要为可逆、影响小、只是复述实现的改动写测试。
- 跑与本次改动相称的测试，并完成必要检查。这些通过之后，只有出现新改动、新失败或尚未解决的疑点时，才扩大或重复测试；否则继续把任务做完。
- 收尾删掉本次产生、之后用不上的临时文件。

## 工具与并行

- 搜索文件或文本优先使用 `rg`、`rg --files`；独立的读取和查询尽量批量执行。
- 网页控制台无 CLI/API 时用已登录的Chrome浏览器；飞书优先 `lark-cli`。
- 只有存在真正独立的工作流，且委派能节省时间或提升质量时才使用子 Agent。
- 共享状态、连续决策和简单任务由当前 Agent 直接完成；委派任务必须有明确输入、输出和完成判据，最终结论由主 Agent 汇总并验证。

## 项目约束（GoWrite）

- **应用与仓库**：应用名为 `GoWrite`，Git 仓库为 `git@github.com:gzp233/goWrite.git`，Go Module 为 `github.com/gzp233/goWrite`。
- **核心技术栈**：纯 Go（禁止 CGO），使用 `github.com/egoist/mygo` 纯 Go GPU 原生 UI（编辑器优先基于 `mygo/ui/richtext`），禁止引入 WebView、HTML/JS 或 Node.js 构建链；本地全文索引使用纯 Go `modernc.org/sqlite` + FTS5 中文 Bigram。
- **目录结构约束**：
  - `cmd/app/`：应用入口、配置加载与 `mygo` 窗口初始化
  - `internal/theme/`：日间暖灰卡纸（Warm Stone）与夜间暮夜浮卡（Dark Layered）配色与 Token
  - `internal/model/`：Book、Chapter、Character（含按章 `state_log`）、Foreshadowing、Timeline 领域模型
  - `internal/store/`：Markdown + YAML 本地仓库读写、SQLite FTS5 索引、`fsnotify` 监听及历史副本管理
  - `internal/editor/`：基于 `mygo/ui/richtext` 的所见即所得桥接与 AI 红绿 Diff 状态机
  - `internal/ai/`：DeepSeek HTTP SSE 与 `agy` CLI（`stdin` + `--output-format stream-json`）流式 Provider 及非 RAG 上下文拼装
  - `internal/sync/`：OSS / S3 / R2 SHA-256 增量同步与 Conflict Copy 防丢稿机制
  - `internal/updater/`：基于 GitHub Releases 的版本检查与自动更新
  - `internal/ui/`：三栏分层卡片主界面及各独立视图
  - `config.example.yaml`：配置模板（空占位符）
  - `.github/workflows/ci.yml`：在 M1 初始化 `go.mod` 时接入自动化测试 CI
- **产品规则**：
  - Local-First，Markdown + YAML 为唯一真相源；`book.yaml` 决定卷章顺序，章节文件使用稳定 ID，调序不改 ID。
  - 章节支持可配置时间间隔（秒）的定时自动保存，以及手动保存、关闭章节页或关闭软件时自动保存；仅当正文发生实际变化时生成差异历史副本（默认保留最近 10 次）。
  - 角色 `state_log` 按章节序号记录，切换早期章节或执行 AI 校验时仅读取当前章及之前的状态节点。
  - AI 冲突检查采用手动触发与完章一键体检，不后台打断写作。
  - **密钥与配置规则**：AI Provider API Key 与 OSS AccessKey/Secret 仅在应用内配置页面保存至系统用户配置目录（如 `~/Library/Application Support/GoWrite/config.yaml`）或本地被忽略的 `config.local.yaml`，严禁提交到 Git 仓库或写入 OSS 同步的 Workspace 目录；`config.example.yaml` 仅保留空占位符。
- **自动化测试要求**：`go test -race ./...` 需覆盖 `model`、`store`、`editor`、`ai`、`sync`、`updater` 核心逻辑，并在 M1 初始化 `go.mod` 后接入 `.github/workflows/ci.yml`。
