package editor

import "testing"

func TestComputeRuneDiffAndAccept(t *testing.T) {
	orig := "残阳如血。\n他双手十指完整地扣住剑柄，左手食指轻轻敲击着剑鞘。\n罡风呼啸。"
	target := "他双手十指完整地扣住剑柄，左手食指轻轻敲击着剑鞘。"
	proposed := "他垂下微残的左手，仅用尚存的四指稳稳压住鞘口。"

	segs := ComputeRuneDiff(target, proposed)
	var hasDel, hasIns bool
	for _, seg := range segs {
		if seg.Op == DiffDelete {
			hasDel = true
		}
		if seg.Op == DiffInsert {
			hasIns = true
		}
	}
	if !hasDel || !hasIns {
		t.Fatalf("expected both delete and insert segments, got %+v", segs)
	}

	sess := NewReviewSession("逻辑冲突", "DeepSeek", []string{"@林渊"}, 0, 0, target)
	sess.SetProposal([]ConflictItem{{Evidence: "ch_040", Message: "左手缺食指"}}, proposed)
	updated, ok := sess.AcceptText(orig)
	if !ok {
		t.Fatalf("expected Accept to succeed")
	}
	if updated != "残阳如血。\n他垂下微残的左手，仅用尚存的四指稳稳压住鞘口。\n罡风呼啸。" {
		t.Fatalf("unexpected updated text: %q", updated)
	}
	if sess.State != ReviewAccepted {
		t.Fatalf("expected ReviewAccepted state")
	}
}

func TestReviewSessionSelectionUsesPlainTextOffsets(t *testing.T) {
	// A selection that contains Markdown formatting: the offsets the editor
	// reports are plain-text runes, so resolve must work on plain text too.
	b := NewBridge("第一段落有**加粗**文字。\n\n第二段落在这里。", true, 17)
	plain := b.PlainText()
	sess := NewReviewSession("检查", "p", nil, 0, len([]rune(plain)), plain)
	sess.SetProposal(nil, "改写后的整章文本。")

	start, end, ok := sess.Resolve(plain)
	if !ok || start != 0 || end != len([]rune(plain)) {
		t.Fatalf("expected full plain-text range, got start=%d end=%d ok=%v", start, end, ok)
	}
	if !b.ReplaceRuneRange(start, end, sess.ProposedText) {
		t.Fatalf("expected ReplaceRuneRange to succeed")
	}
	if got := b.PlainText(); got != "改写后的整章文本。" {
		t.Fatalf("unexpected document after replace: %q", got)
	}

	// A proposal goes stale once the text changes underneath it.
	stale := NewReviewSession("检查", "p", nil, 0, 3, "第一段")
	stale.SetProposal(nil, "新开头")
	if _, _, ok := stale.Resolve("别的正文"); ok {
		t.Fatalf("expected stale selection to be rejected")
	}
}

func TestBridgeMarkdownRoundTripAndIndentTheme(t *testing.T) {
	md := "## 山顶对峙\n\n残阳如血，天元山顶的罡风呼啸而过。\n\n> 断铁剑沉寂无声。"
	b := NewBridge(md, true, 17)
	if b.PlainText() == "" {
		t.Fatalf("expected non-empty plain text")
	}
	if b.RichTextTheme().FirstLineIndent != 2.0 {
		t.Fatalf("expected 2em first line indent")
	}
	b.CNIndent = false
	if b.RichTextTheme().FirstLineIndent != 0 {
		t.Fatalf("expected 0 indent when disabled")
	}
	b.Doc.InsertText("\n\n新增段落")
	if !b.MarkChanged() {
		t.Fatalf("expected dirty after insert")
	}
	b.MarkSaved()
	if b.Dirty {
		t.Fatalf("expected clean after MarkSaved")
	}
}

func TestBridgeFindSelectAndReplaceAll(t *testing.T) {
	b := NewBridge("林渊拔出断铁剑，林渊又看了看断铁剑。", true, 17)
	matches := b.FindAll("断铁剑")
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches for 断铁剑, got %+v", matches)
	}
	if !b.SelectRange(matches[0].Start, matches[0].End) {
		t.Fatalf("expected SelectRange to succeed")
	}
	sel, st, en := b.SelectedText()
	if sel != "断铁剑" || st != matches[0].Start || en != matches[0].End {
		t.Fatalf("unexpected selection after SelectRange: %q (%d,%d)", sel, st, en)
	}

	// Single replacement
	if !b.ReplaceRuneRange(matches[0].Start, matches[0].End, "玄铁剑") {
		t.Fatalf("expected ReplaceRuneRange to succeed")
	}
	if got := b.PlainText(); got != "林渊拔出玄铁剑，林渊又看了看断铁剑。" {
		t.Fatalf("unexpected text after single replace: %q", got)
	}

	// Replace all remaining occurrences of 林渊
	count := b.ReplaceAllMatches("林渊", "陈长老")
	if count != 2 {
		t.Fatalf("expected 2 replacements, got %d", count)
	}
	if got := b.PlainText(); got != "陈长老拔出玄铁剑，陈长老又看了看断铁剑。" {
		t.Fatalf("unexpected text after ReplaceAllMatches: %q", got)
	}
	if !b.Dirty {
		t.Fatalf("expected bridge marked dirty after ReplaceAllMatches")
	}
}
