package model

import "strings"

// ConflictRule is a user-defined consistency check stored in
// wiki/conflict_rules.yaml. It lets a book declare its own hard constraints
// instead of the app hard-coding one demo chapter's wording.
//
// A rule fires when a character's state_log entry (at or before the current
// chapter) contains StateContains and the text under review contains
// TextContains. Both halves are plain substrings, so authors can write rules
// for any setting: a lost finger, a broken sword, a sealed cultivation realm.
type ConflictRule struct {
	ID            string `yaml:"id"`
	Title         string `yaml:"title"`
	StateContains string `yaml:"state_contains"`
	TextContains  string `yaml:"text_contains"`
	Message       string `yaml:"message"`
}

// Valid reports whether the rule can ever match. Rules missing either half are
// ignored rather than silently matching everything.
func (r ConflictRule) Valid() bool {
	return strings.TrimSpace(r.StateContains) != "" && strings.TrimSpace(r.TextContains) != ""
}

// RuleHit is one rule that fired, with the evidence needed to explain it.
type RuleHit struct {
	Rule           ConflictRule
	Character      string
	StateChapterID string
	StateLabel     string
}

// EvaluateConflictRules checks every character state node visible at
// currentChapterID against text. States recorded in later chapters are ignored,
// so editing an early chapter never reports future plot points.
func EvaluateConflictRules(
	order map[string]int,
	characters []*Character,
	currentChapterID string,
	rules []ConflictRule,
	text string,
) []RuleHit {
	var applicable []ConflictRule
	for _, r := range rules {
		if r.Valid() {
			applicable = append(applicable, r)
		}
	}
	if len(applicable) == 0 || text == "" {
		return nil
	}

	var hits []RuleHit
	for _, c := range characters {
		if c == nil {
			continue
		}
		for _, st := range c.StatesUpTo(order, currentChapterID) {
			for _, r := range applicable {
				if !strings.Contains(st.Label, r.StateContains) {
					continue
				}
				if !strings.Contains(text, r.TextContains) {
					continue
				}
				hits = append(hits, RuleHit{
					Rule:           r,
					Character:      c.Name,
					StateChapterID: st.ChapterID,
					StateLabel:     st.Label,
				})
			}
		}
	}
	return hits
}
