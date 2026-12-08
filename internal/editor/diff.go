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

// ReviewSession manages the inline AI review and red/green Diff state machine.
type ReviewSession struct {
	State          ReviewState
	Title          string
	ProviderName   string
	ContextPills   []string
	Conflicts      []ConflictItem
	TargetStart    int
	TargetEnd      int
	OriginalText   string
	ProposedText   string
	Segments       []DiffSegment
}

// ComputeRuneDiff calculates a rune-level LCS diff grouped into contiguous Equal/Delete/Insert segments.
func ComputeRuneDiff(oldStr, newStr string) []DiffSegment {
	a := []rune(oldStr)
	b := []rune(newStr)
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil
	}
	if n == 0 {
		return []DiffSegment{{Op: DiffInsert, Text: newStr}}
	}
	if m == 0 {
		return []DiffSegment{{Op: DiffDelete, Text: oldStr}}
	}

	// DP table for LCS
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	var raw []DiffSegment
	push := func(op DiffOp, r rune) {
		if len(raw) > 0 && raw[len(raw)-1].Op == op {
			raw[len(raw)-1].Text += string(r)
			return
		}
		raw = append(raw, DiffSegment{Op: op, Text: string(r)})
	}

	i, j := 0, 0
	for i < n && j < m {
		if a[i] == b[j] {
			push(DiffEqual, a[i])
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			push(DiffDelete, a[i])
			i++
		} else {
			push(DiffInsert, b[j])
			j++
		}
	}
	for ; i < n; i++ {
		push(DiffDelete, a[i])
	}
	for ; j < m; j++ {
		push(DiffInsert, b[j])
	}
	return raw
}

func NewReviewSession(title, provider string, contextPills []string, start, end int, original string) *ReviewSession {
	return &ReviewSession{
		State:        ReviewStreaming,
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

func (r *ReviewSession) Dismiss() {
	r.State = ReviewDismissed
}

// Accept applies ProposedText over the original chapter content and transitions to ReviewAccepted.
func (r *ReviewSession) Accept(fullBody string) (string, bool) {
	if r == nil || r.State != ReviewReady || r.ProposedText == "" {
		return fullBody, false
	}
	runes := []rune(fullBody)
	if r.TargetStart >= 0 && r.TargetEnd > r.TargetStart && r.TargetEnd <= len(runes) {
		if string(runes[r.TargetStart:r.TargetEnd]) == r.OriginalText {
			updated := string(runes[:r.TargetStart]) + r.ProposedText + string(runes[r.TargetEnd:])
			r.State = ReviewAccepted
			return updated, true
		}
	}
	if r.OriginalText != "" && strings.Contains(fullBody, r.OriginalText) {
		updated := strings.Replace(fullBody, r.OriginalText, r.ProposedText, 1)
		r.State = ReviewAccepted
		return updated, true
	}
	return fullBody, false
}
