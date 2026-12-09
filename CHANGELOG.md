# 更新日志

## Unreleased

## 0.1.1

- 新增小说永久删除。保存失败时会保留当前稿件，原章节被移走时可以另存草稿，外部修改会保留完整的冲突副本。
- 云同步按工作区前缀隔离，备份失败时保留云端原稿。升级后需要配置前缀，旧云端文件保留在原位置。OSS 和 R2 同步删除时会保留原对象。
- 修复 AI 请求取消和结果串章的问题，采纳改写前先备份当前正文，并为网络响应设置大小限制。
- 更新包使用 Ed25519 签名并在下载前校验签名清单。升级 Go 和富文本解析相关依赖，在 CI 中执行漏洞扫描。

## 0.1.0

- 初始化 GoWrite 跨平台纯 Go 小说创作工作台（macOS & Windows）
- 实现 Local-First Markdown + YAML 存储、`book.yaml` 卷章调序与差异历史副本（默认保留 10 份）
- 集成 `mygo/ui/richtext` 所见即所得编辑器、日/夜双主题、专注模式与自定义字体字号
- 集成 `modernc.org/sqlite` FTS5 中文 Bigram 全局全文搜索（`⌘K`）
- 集成按章节过滤的 `state_log`、DeepSeek SSE 与 `agy` CLI 双引擎、红绿 Diff 审查卡片
- 集成 S3 / OSS / R2 增量同步与 Conflict Copy 防丢稿保护
- 支持小说管理、系统配置页面（用户目录持久化）及 GitHub Releases 检查更新
