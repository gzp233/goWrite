package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/gzp233/goWrite/internal/model"
	"gopkg.in/yaml.v3"
)

// BuiltinStyleTemplates returns starter style-guide templates for Chinese web fiction.
func BuiltinStyleTemplates() []model.StyleGuide {
	return []model.StyleGuide{
		{
			ID:         "builtin_style_hook",
			Title:      "黄金三章开篇与章末留钩",
			Category:   "节奏控制",
			Enabled:    true,
			SourceNote: "内置通用网文模板",
			Content:    "1. 开篇三段内切入核心矛盾或主角行动，不做大段背景说明书式铺陈。\n2. 每章保持明确的推进目标与情绪起伏（压抑→破局/反杀/收获）。\n3. 章末尽量留下悬念、危机或新期待，驱动读者点击下一章。",
		},
		{
			ID:         "builtin_style_visual",
			Title:      "动作与对话画面感",
			Category:   "叙事文风",
			Enabled:    true,
			SourceNote: "内置通用网文模板",
			Content:    "1. 用具体动作、神态、环境细节展现情绪，减少“他很愤怒”“他非常震惊”等抽象总结。\n2. 对话贴合角色身份与性格，避免所有人物说话腔调雷同。\n3. 打斗与博弈突出招式克制、代价与临场应变，避免只报技能名字。",
		},
	}
}

// BuiltinTabooTemplates returns starter taboo rules for Chinese web fiction.
func BuiltinTabooTemplates() []model.TabooRule {
	return []model.TabooRule{
		{
			ID:          "builtin_taboo_iq",
			Title:       "主角圣母降智或无故吃瘪",
			Category:    "人设毒点",
			Severity:    "high",
			Enabled:     true,
			SourceNote:  "内置通用避坑模板",
			Description: "避免主角明明有反制手段却机械放虎归山，或为强行推进剧情而突然降智、无理由受辱忍气吞声。",
		},
		{
			ID:          "builtin_taboo_infodump",
			Title:       "大段设定说教与水字数",
			Category:    "节奏毒点",
			Severity:    "warn",
			Enabled:     true,
			SourceNote:  "内置通用避坑模板",
			Description: "避免脱离剧情冲突连续数段堆砌世界观百科、修炼等级介绍或重复心理独白，世界观应随事件自然带出。",
		},
		{
			ID:          "builtin_taboo_power",
			Title:       "战力体系前后崩坏",
			Category:    "逻辑毒点",
			Severity:    "high",
			Enabled:     true,
			SourceNote:  "内置通用避坑模板",
			Description: "严禁无合理解释的跨大境界轻松碾压，或同一件法宝/伤势在不同章节表现自相矛盾。",
		},
	}
}

// LoadGlobalStyleTemplates reads global style templates from dir/style_guide.yaml.
// When the file does not exist yet, it returns BuiltinStyleTemplates without writing disk.
func LoadGlobalStyleTemplates(dir string) ([]model.StyleGuide, error) {
	if dir == "" {
		return BuiltinStyleTemplates(), nil
	}
	data, err := os.ReadFile(filepath.Join(dir, "style_guide.yaml"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return BuiltinStyleTemplates(), nil
		}
		return nil, err
	}
	var list []model.StyleGuide
	if err := yaml.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	return list, nil
}

// SaveGlobalStyleTemplates atomically writes global style templates to dir/style_guide.yaml.
func SaveGlobalStyleTemplates(dir string, list []model.StyleGuide) error {
	return saveTemplateYAML(dir, "style_guide.yaml", list)
}

// LoadGlobalTabooTemplates reads global taboo templates from dir/taboos.yaml.
// When the file does not exist yet, it returns BuiltinTabooTemplates without writing disk.
func LoadGlobalTabooTemplates(dir string) ([]model.TabooRule, error) {
	if dir == "" {
		return BuiltinTabooTemplates(), nil
	}
	data, err := os.ReadFile(filepath.Join(dir, "taboos.yaml"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return BuiltinTabooTemplates(), nil
		}
		return nil, err
	}
	var list []model.TabooRule
	if err := yaml.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	return list, nil
}

// SaveGlobalTabooTemplates atomically writes global taboo templates to dir/taboos.yaml.
func SaveGlobalTabooTemplates(dir string, list []model.TabooRule) error {
	return saveTemplateYAML(dir, "taboos.yaml", list)
}

func saveTemplateYAML(dir, fileName string, payload any) error {
	if dir == "" {
		return errors.New("全局模板目录不能为空")
	}
	data, err := yaml.Marshal(payload)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return WriteRootAtomic(root, fileName, data, nil)
}

// MergeStyleGuides appends items from src whose Title is not already present in dst.
func MergeStyleGuides(dst, src []model.StyleGuide, newID func() string) ([]model.StyleGuide, int) {
	seen := make(map[string]bool, len(dst))
	for _, item := range dst {
		seen[item.Title] = true
	}
	out := slices.Clone(dst)
	added := 0
	for _, item := range src {
		if item.Title == "" || seen[item.Title] {
			continue
		}
		seen[item.Title] = true
		cp := item
		if newID != nil {
			cp.ID = newID()
		}
		out = append(out, cp)
		added++
	}
	return out, added
}

// MergeTabooRules appends items from src whose Title is not already present in dst.
func MergeTabooRules(dst, src []model.TabooRule, newID func() string) ([]model.TabooRule, int) {
	seen := make(map[string]bool, len(dst))
	for _, item := range dst {
		seen[item.Title] = true
	}
	out := slices.Clone(dst)
	added := 0
	for _, item := range src {
		if item.Title == "" || seen[item.Title] {
			continue
		}
		seen[item.Title] = true
		cp := item
		if newID != nil {
			cp.ID = newID()
		}
		out = append(out, cp)
		added++
	}
	return out, added
}
