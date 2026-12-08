# 更新日志

## Unreleased

## 0.1.0

- 初始化 GoWrite 跨平台纯 Go 小说创作工作台（macOS & Windows）
- 实现 Local-First Markdown + YAML 存储、`book.yaml` 卷章调序与差异历史副本（默认保留 10 份）
- 集成 `mygo/ui/richtext` 所见即所得编辑器、日/夜双主题、专注模式与自定义字体字号
- 集成 `modernc.org/sqlite` FTS5 中文 Bigram 全局全文搜索（`⌘K`）
- 集成按章节过滤的 `state_log`、DeepSeek SSE 与 `agy` CLI 双引擎、红绿 Diff 审查卡片
- 集成 S3 / OSS / R2 增量同步与 Conflict Copy 防丢稿保护
- 支持小说管理、系统配置页面（用户目录持久化）及 GitHub Releases 检查更新
