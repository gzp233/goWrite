package editor

import (
	"slices"
	"strings"
)

type DiffOp uint8

const (
	DiffEqual DiffOp = iota
	DiffDelete
	DiffInsert
)

type DiffSegment struct {
	Op   DiffOp
	Text string
}

type ReviewState uint8

const (
	ReviewIdle ReviewState = iota
	ReviewStreaming
	ReviewReady
	ReviewAccepted
	ReviewDismissed
)

type ConflictItem struct {
	Evidence string
	Message  string
}

// ReviewScope says which text a proposal replaces.
type ReviewScope uint8

const (
	// ReviewScopeSelection replaces a rune range inside the document.
	ReviewScopeSelection ReviewScope = iota
	// ReviewScopeDocument replaces the whole chapter.
	ReviewScopeDocument
)

// ReviewSession manages the inline AI review and red/green Diff state machine.
type ReviewSession struct {
	State        ReviewState
	Scope        ReviewScope
	Title        string
	ProviderName string
	ContextPills []string
	Conflicts    []ConflictItem
	TargetStart  int
	TargetEnd    int
	OriginalText string
	ProposedText string
	Segments     []DiffSegment
}

// ComputeRuneDiff calculates a rune-level diff grouped into contiguous
// Equal/Delete/Insert segments.
//
// The whole-document LCS table used to be O(n×m) ints: two 4000-rune drafts
// allocated ≈128MB per call and the history dialog ran it on every repaint.
// This version trims the common prefix and suffix first, diffs the remaining
// middle with a bounded table, and falls back to line-level diffing (then to a
// single replace block) when the middle is still too large.
func ComputeRuneDiff(oldStr, newStr string) []DiffSegment {
	a := []rune(oldStr)
	b := []rune(newStr)
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	if len(a) == 0 {
		return []DiffSegment{{Op: DiffInsert, Text: newStr}}
	}
	if len(b) == 0 {
		return []DiffSegment{{Op: DiffDelete, Text: oldStr}}
	}

	var segs []DiffSegment
	push := func(op DiffOp, s string) {
		if s == "" {
			return
		}
		if n := len(segs); n > 0 && segs[n-1].Op == op {
			segs[n-1].Text += s
			return
		}
		segs = append(segs, DiffSegment{Op: op, Text: s})
	}

	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}

	push(DiffEqual, string(a[:prefix]))
	midA := a[prefix : len(a)-suffix]
	midB := b[prefix : len(b)-suffix]
	for _, seg := range diffMiddle(midA, midB) {
		push(seg.Op, seg.Text)
	}
	push(DiffEqual, string(a[len(a)-suffix:]))
	return segs
}

// diffCellBudget caps the LCS table at ~400k cells (1.6MB of int32), which
// keeps a single diff under a few milliseconds.
const diffCellBudget = 400_000

func diffMiddle(a, b []rune) []DiffSegment {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	if len(a) == 0 {
		return []DiffSegment{{Op: DiffInsert, Text: string(b)}}
	}
	if len(b) == 0 {
		return []DiffSegment{{Op: DiffDelete, Text: string(a)}}
	}
	if len(a)*len(b) <= diffCellBudget {
		return diffRunesLCS(a, b)
	}
	// Too large for character-level LCS: compare lines instead, which keeps the
	// dialog responsive and still points at the changed paragraphs.
	return diffLinesLCS(string(a), string(b))
}

func diffRunesLCS(a, b []rune) []DiffSegment {
	n, m := len(a), len(b)
	// Flat int32 table: dp[i*(m+1)+j] is the LCS length of a[i:] and b[j:].
	width := m + 1
	dp := make([]int32, (n+1)*width)
	for i := n - 1; i >= 0; i-- {
		row := i * width
		next := (i + 1) * width
		for j := m - 1; j >= 0; j-- {
			switch {
			case a[i] == b[j]:
				dp[row+j] = dp[next+j+1] + 1
			case dp[next+j] >= dp[row+j+1]:
				dp[row+j] = dp[next+j]
			default:
				dp[row+j] = dp[row+j+1]
			}
		}
	}

	var segs []DiffSegment
	push := func(op DiffOp, s string) {
		if s == "" {
			return
		}
		if len(segs) > 0 && segs[len(segs)-1].Op == op {
			segs[len(segs)-1].Text += s
			return
		}
		segs = append(segs, DiffSegment{Op: op, Text: s})
	}

	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			push(DiffEqual, string(a[i]))
			i++
			j++
		case dp[(i+1)*width+j] >= dp[i*width+j+1]:
			push(DiffDelete, string(a[i]))
			i++
		default:
			push(DiffInsert, string(b[j]))
			j++
		}
	}
	for ; i < n; i++ {
		push(DiffDelete, string(a[i]))
	}
	for ; j < m; j++ {
		push(DiffInsert, string(b[j]))
	}
	return segs
}

// diffLinesLCS diffs by line and refines hunks whose lines pair up one-to-one,
// so a rewritten sentence inside a paragraph still shows character detail.
func diffLinesLCS(oldStr, newStr string) []DiffSegment {
	al := strings.Split(oldStr, "\n")
	bl := strings.Split(newStr, "\n")
	if len(al)*len(bl) > diffCellBudget {
		return []DiffSegment{
			{Op: DiffDelete, Text: oldStr},
			{Op: DiffInsert, Text: newStr},
		}
	}

	width := len(bl) + 1
	dp := make([]int32, (len(al)+1)*width)
	for i := len(al) - 1; i >= 0; i-- {
		row := i * width
		next := (i + 1) * width
		for j := len(bl) - 1; j >= 0; j-- {
			switch {
			case al[i] == bl[j]:
				dp[row+j] = dp[next+j+1] + 1
			case dp[next+j] >= dp[row+j+1]:
				dp[row+j] = dp[next+j]
			default:
				dp[row+j] = dp[row+j+1]
			}
		}
	}

	type lineOp struct {
		op  DiffOp
		idx int
	}
	var ops []lineOp
	i, j := 0, 0
	for i < len(al) && j < len(bl) {
		switch {
		case al[i] == bl[j]:
			ops = append(ops, lineOp{DiffEqual, i})
			i++
			j++
		case dp[(i+1)*width+j] >= dp[i*width+j+1]:
			ops = append(ops, lineOp{DiffDelete, i})
			i++
		default:
			ops = append(ops, lineOp{DiffInsert, j})
			j++
		}
	}
	for ; i < len(al); i++ {
		ops = append(ops, lineOp{DiffDelete, i})
	}
	for ; j < len(bl); j++ {
		ops = append(ops, lineOp{DiffInsert, j})
	}

	// Lines are joined by "\n". A separator newline sits between consecutive
	// groups and is always unchanged, so it is emitted once as Equal; that keeps
	// "equal+insert == new" and "equal+delete == old" true.
	var segs []DiffSegment
	push := func(op DiffOp, s string) {
		if s == "" {
			return
		}
		if len(segs) > 0 && segs[len(segs)-1].Op == op {
			segs[len(segs)-1].Text += s
			return
		}
		segs = append(segs, DiffSegment{Op: op, Text: s})
	}

	firstGroup := true
	separate := func() {
		if !firstGroup {
			push(DiffEqual, "\n")
		}
		firstGroup = false
	}

	for k := 0; k < len(ops); {
		if ops[k].op == DiffEqual {
			separate()
			var run []string
			for k < len(ops) && ops[k].op == DiffEqual {
				run = append(run, al[ops[k].idx])
				k++
			}
			push(DiffEqual, strings.Join(run, "\n"))
			continue
		}
		var del, ins []string
		for k < len(ops) && ops[k].op == DiffDelete {
			del = append(del, al[ops[k].idx])
			k++
		}
		for k < len(ops) && ops[k].op == DiffInsert {
			ins = append(ins, bl[ops[k].idx])
			k++
		}
		separate()
		if len(del) == len(ins) && len(del) > 1 {
			for p := range del {
				if p > 0 {
					push(DiffEqual, "\n")
				}
				for _, seg := range diffRunesLCS([]rune(del[p]), []rune(ins[p])) {
					push(seg.Op, seg.Text)
				}
			}
			continue
		}
		push(DiffDelete, strings.Join(del, "\n"))
		push(DiffInsert, strings.Join(ins, "\n"))
	}
	return segs
}

func NewReviewSession(title, provider string, contextPills []string, start, end int, original string) *ReviewSession {
	scope := ReviewScopeDocument
	if start >= 0 && end > start && start != end {
		scope = ReviewScopeSelection
	}
	return &ReviewSession{
		State:        ReviewStreaming,
		Scope:        scope,
		Title:        title,
		ProviderName: provider,
		ContextPills: slices.Clone(contextPills),
		TargetStart:  start,
		TargetEnd:    end,
		OriginalText: original,
	}
}

func (r *ReviewSession) SetProposal(conflicts []ConflictItem, proposed string) {
	r.Conflicts = slices.Clone(conflicts)
	r.ProposedText = strings.TrimSpace(proposed)
	r.Segments = ComputeRuneDiff(r.OriginalText, r.ProposedText)
	r.State = ReviewReady
}

// SetConflictsOnly publishes rule hints without a proposed rewrite, so the
// card can warn without offering an Accept action that would change nothing.
func (r *ReviewSession) SetConflictsOnly(conflicts []ConflictItem) {
	r.Conflicts = slices.Clone(conflicts)
	r.ProposedText = ""
	r.Segments = nil
	r.State = ReviewDismissed
}

// AcceptText applies the resolved range to plain text, for callers that work
// without an editor document (tests, exports). The editor path uses
// Bridge.ReplaceRuneRange instead, which preserves formatting.
func (r *ReviewSession) AcceptText(currentPlain string) (string, bool) {
	start, end, ok := r.Resolve(currentPlain)
	if !ok {
		return currentPlain, false
	}
	runes := []rune(currentPlain)
	updated := string(runes[:start]) + r.ProposedText + string(runes[end:])
	r.State = ReviewAccepted
	return updated, true
}

func (r *ReviewSession) Dismiss() {
	r.State = ReviewDismissed
}

// Resolve reports the plain-text rune range the proposal replaces, and whether
// the chapter still matches what the AI reviewed.
//
// The old Accept searched for OriginalText in the Markdown source, which either
// failed as soon as the selection contained **bold** markers or replaced the
// first matching occurrence somewhere else in the chapter. Resolve works purely
// in plain-text offsets, which is what the editor and the selection report.
func (r *ReviewSession) Resolve(currentPlain string) (start, end int, ok bool) {
	if r == nil || r.State != ReviewReady || r.ProposedText == "" {
		return 0, 0, false
	}
	plain := []rune(currentPlain)
	if r.Scope == ReviewScopeSelection {
		if r.TargetStart < 0 || r.TargetEnd > len(plain) || r.TargetEnd <= r.TargetStart {
			return 0, 0, false
		}
		if string(plain[r.TargetStart:r.TargetEnd]) != r.OriginalText {
			return 0, 0, false
		}
		return r.TargetStart, r.TargetEnd, true
	}
	// Whole-chapter review: only accept while the chapter is unchanged.
	if strings.TrimSpace(currentPlain) == strings.TrimSpace(r.OriginalText) {
		return 0, len(plain), true
	}
	// A caller may hand in a fragment with no explicit range. Locate it only
	// when the match is unique; replacing an arbitrary first occurrence is how
	// the old code corrupted unrelated paragraphs.
	if r.OriginalText != "" {
		if idx := strings.Index(currentPlain, r.OriginalText); idx >= 0 {
			if strings.Index(currentPlain[idx+1:], r.OriginalText) < 0 {
				start := len([]rune(currentPlain[:idx]))
				return start, start + len([]rune(r.OriginalText)), true
			}
		}
	}
	return 0, 0, false
}
