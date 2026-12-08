package ui

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"github.com/gzp233/goWrite/internal/config"
)

// shortID returns a 6-hex-char random suffix. Entry IDs must not be derived
// from slice lengths: creating one, deleting it, and creating another would
// reuse the ID and overwrite the earlier file.
func shortID() string {
	var b [3]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%06d", 0)
	}
	return hex.EncodeToString(b[:])
}

const (
	SaveLabelManualAndClose   = "手动保存 + 关闭章节/软件时自动保存"
	SaveLabelIntervalAndClose = "定时自动保存 + 关闭章节/软件时自动保存"
	SaveLabelManualOnly       = "仅手动保存（快捷键保存）"

	ThemeLabelSystem = "跟随系统"
	ThemeLabelLight  = "日间暖灰卡纸"
	ThemeLabelDark   = "夜间暮夜浮卡"

	ProviderLabelDeepSeek = "DeepSeek"
	ProviderLabelAgyCLI   = "Agy CLI"

	FSFilterAll         = "全部状态"
	FSFilterPlanted     = "已埋下"
	FSFilterProgressing = "推进中"
	FSFilterResolved    = "已回收"
	FSFilterAbandoned   = "已废弃"

	FontLabelSystem = "系统字体"
)

type fontChoice struct {
	Label  string
	Family string
}

var sharedFontChoices = []fontChoice{
	{Label: FontLabelSystem, Family: ""},
	{Label: "苹方 (PingFang SC)", Family: "PingFang SC"},
	{Label: "宋体 (Songti SC)", Family: "Songti SC"},
	{Label: "华文宋体 (STSong)", Family: "STSong"},
	{Label: "楷体 (Kaiti SC)", Family: "Kaiti SC"},
	{Label: "冬青黑体 (Hiragino Sans GB)", Family: "Hiragino Sans GB"},
	{Label: "微软雅黑 (Microsoft YaHei)", Family: "Microsoft YaHei"},
	{Label: "等宽字体 (Menlo)", Family: "Menlo"},
	{Label: "衬线字体 (Georgia)", Family: "Georgia"},
}

func fontOptions() []string {
	out := make([]string, len(sharedFontChoices))
	for i, c := range sharedFontChoices {
		out[i] = c.Label
	}
	return out
}

func fontFamilyToLabel(family string) string {
	for _, c := range sharedFontChoices {
		if c.Family == family {
			return c.Label
		}
	}
	return FontLabelSystem
}

func labelToFontFamily(label string) string {
	for _, c := range sharedFontChoices {
		if c.Label == label {
			return c.Family
		}
	}
	return ""
}

var editorFontSizes = []int{14, 16, 17, 18, 20, 22, 24, 26}

func editorFontSizeOptions() []string {
	out := make([]string, len(editorFontSizes))
	for i, sz := range editorFontSizes {
		out[i] = fmt.Sprintf("%d 号字", sz)
	}
	return out
}

func fontSizeToLabel(sz int) string {
	for _, v := range editorFontSizes {
		if v == sz {
			return fmt.Sprintf("%d 号字", v)
		}
	}
	return "17 号字"
}

func labelToFontSize(label string) int {
	for _, v := range editorFontSizes {
		if fmt.Sprintf("%d 号字", v) == label {
			return v
		}
	}
	return 17
}

var uiFontSizes = []int{12, 13, 14, 15, 16, 18}

func uiFontSizeOptions() []string {
	out := make([]string, len(uiFontSizes))
	for i, sz := range uiFontSizes {
		out[i] = fmt.Sprintf("%d 号字", sz)
	}
	return out
}

func uiFontSizeToLabel(sz int) string {
	for _, v := range uiFontSizes {
		if v == sz {
			return fmt.Sprintf("%d 号字", v)
		}
	}
	return "14 号字"
}

func labelToUIFontSize(label string) int {
	for _, v := range uiFontSizes {
		if fmt.Sprintf("%d 号字", v) == label {
			return v
		}
	}
	return 14
}

func saveModeOptions() []string {
	return []string{SaveLabelManualAndClose, SaveLabelIntervalAndClose, SaveLabelManualOnly}
}

func saveModeToLabel(mode string) string {
	switch mode {
	case config.SaveModeIntervalAndClose:
		return SaveLabelIntervalAndClose
	case config.SaveModeManualOnly:
		return SaveLabelManualOnly
	default:
		return SaveLabelManualAndClose
	}
}

func labelToSaveMode(label string) string {
	switch label {
	case SaveLabelIntervalAndClose:
		return config.SaveModeIntervalAndClose
	case SaveLabelManualOnly:
		return config.SaveModeManualOnly
	default:
		return config.SaveModeManualAndClose
	}
}

func themeModeOptions() []string {
	return []string{ThemeLabelSystem, ThemeLabelLight, ThemeLabelDark}
}

func themeModeToLabel(mode string) string {
	switch mode {
	case "light":
		return ThemeLabelLight
	case "dark":
		return ThemeLabelDark
	default:
		return ThemeLabelSystem
	}
}

func labelToThemeMode(label string) string {
	switch label {
	case ThemeLabelLight:
		return "light"
	case ThemeLabelDark:
		return "dark"
	default:
		return "system"
	}
}

func providerOptions() []string {
	return []string{ProviderLabelDeepSeek, ProviderLabelAgyCLI}
}

func providerToLabel(p string) string {
	if p == "agy" {
		return ProviderLabelAgyCLI
	}
	return ProviderLabelDeepSeek
}

func labelToProvider(label string) string {
	if label == ProviderLabelAgyCLI {
		return "agy"
	}
	return "deepseek"
}

func foreshadowFilterOptions() []string {
	return []string{FSFilterAll, FSFilterPlanted, FSFilterProgressing, FSFilterResolved, FSFilterAbandoned}
}

func foreshadowStatusOptions() []string {
	return []string{FSFilterPlanted, FSFilterProgressing, FSFilterResolved, FSFilterAbandoned}
}

func foreshadowStatusToLabel(status string) string {
	switch status {
	case "planted":
		return FSFilterPlanted
	case "progressing":
		return FSFilterProgressing
	case "resolved":
		return FSFilterResolved
	case "abandoned":
		return FSFilterAbandoned
	case "all":
		return FSFilterAll
	default:
		return FSFilterPlanted
	}
}

func labelToForeshadowStatus(label string) string {
	switch label {
	case FSFilterPlanted:
		return "planted"
	case FSFilterProgressing:
		return "progressing"
	case FSFilterResolved:
		return "resolved"
	case FSFilterAbandoned:
		return "abandoned"
	default:
		return "all"
	}
}

func chapterStatusToLabel(status string) string {
	if status == "completed" {
		return "已完稿"
	}
	return "草稿中"
}

func searchKindToLabel(kind string) string {
	switch kind {
	case "chapter":
		return "章节"
	case "character":
		return "角色"
	case "world":
		return "世界观"
	case "foreshadowing":
		return "伏笔"
	default:
		return "条目"
	}
}
