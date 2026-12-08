package model

import "testing"

func TestCharacterStatesUpToFiltersFutureChapters(t *testing.T) {
	book := &Book{
		ID: "b1",
		Volumes: []Volume{
			{ID: "v1", Name: "V1", ChapterIDs: []string{"ch_001", "ch_012", "ch_040", "ch_085"}},
			{ID: "v2", Name: "V2", ChapterIDs: []string{"ch_092"}},
		},
	}
	order := book.ChapterOrderMap()
	char := &Character{
		ID:   "linyuan",
		Name: "林渊",
		StateLog: []StateLogEntry{
			{ChapterID: "ch_092", ChapterSeq: 92, Label: "重塑肉身"},
			{ChapterID: "ch_012", ChapterSeq: 12, Label: "获得断铁剑"},
			{ChapterID: "ch_040", ChapterSeq: 40, Label: "左手缺食指"},
			{ChapterID: "ch_001", ChapterSeq: 1, Label: "初入外门"},
		},
	}

	at12 := char.StatesUpTo(order, "ch_012")
	if len(at12) != 2 || at12[0].ChapterID != "ch_001" || at12[1].ChapterID != "ch_012" {
		t.Fatalf("unexpected states at ch_012: %+v", at12)
	}

	at85 := char.StatesUpTo(order, "ch_085")
	if len(at85) != 3 || at85[2].Label != "左手缺食指" {
		t.Fatalf("expected ch_040 injury visible at ch_085, got %+v", at85)
	}
	if got := char.LatestStateUpTo(order, "ch_085"); got != "左手缺食指" {
		t.Fatalf("unexpected latest state at ch_085: %s", got)
	}

	prev := book.PrecedingChapterIDs("ch_085", 3)
	if len(prev) != 3 || prev[0] != "ch_001" || prev[2] != "ch_040" {
		t.Fatalf("unexpected preceding chapters: %+v", prev)
	}
}

func TestCountWordsModes(t *testing.T) {
	sample := "残阳如血，天元山顶。\n林渊握紧断铁剑！"
	withPunct := CountWords(sample, false)
	hanOnly := CountWords(sample, true)
	if withPunct != 18 {
		t.Fatalf("expected 18 non-space runes, got %d", withPunct)
	}
	if hanOnly != 15 {
		t.Fatalf("expected 15 Han chars, got %d", hanOnly)
	}
}

func TestEvaluateConflictRulesHonorsChapterOrder(t *testing.T) {
	book := &Book{
		ID: "b1",
		Volumes: []Volume{
			{ID: "v1", ChapterIDs: []string{"ch_010", "ch_040", "ch_085"}},
		},
	}
	order := book.ChapterOrderMap()
	chars := []*Character{
		{
			ID: "linyuan", Name: "林渊",
			StateLog: []StateLogEntry{
				{ChapterID: "ch_040", Label: "左手齐根失去食指"},
				{ChapterID: "ch_085", Label: "重塑肉身，手指复生"},
			},
		},
	}
	rules := []ConflictRule{
		{ID: "r1", Title: "缺指", StateContains: "失去食指", TextContains: "食指"},
		{ID: "r2", Title: "无效规则", StateContains: "", TextContains: "食指"}, // ignored
	}

	// Editing before the injury: no state node applies yet.
	if hits := EvaluateConflictRules(order, chars, "ch_010", rules, "左手食指轻敲剑鞘"); len(hits) != 0 {
		t.Fatalf("expected no hits before the state was recorded, got %+v", hits)
	}
	// Editing the chapter where the injury lands: the rule applies.
	hits := EvaluateConflictRules(order, chars, "ch_040", rules, "左手食指轻敲剑鞘")
	if len(hits) != 1 || hits[0].Rule.ID != "r1" || hits[0].Character != "林渊" {
		t.Fatalf("expected the injury rule to fire, got %+v", hits)
	}
	// Text that does not mention the constrained word never triggers.
	if hits := EvaluateConflictRules(order, chars, "ch_040", rules, "他握住剑柄"); len(hits) != 0 {
		t.Fatalf("expected no hit without the trigger word, got %+v", hits)
	}
	// At a later chapter the finger was restored, but the old state node is
	// still at or before it, so the rule keeps firing: state_log is cumulative
	// and a recovery must be expressed as a newer node, not by deleting history.
	if hits := EvaluateConflictRules(order, chars, "ch_085", rules, "食指"); len(hits) != 1 {
		t.Fatalf("expected the historical injury to still apply, got %+v", hits)
	}
}
