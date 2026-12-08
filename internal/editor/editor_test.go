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
	updated, ok := sess.Accept(orig)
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
