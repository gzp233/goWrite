package store

import (
	"fmt"
	"strings"

	"github.com/gzp233/goWrite/internal/model"
)

type ExportFormat string

const (
	ExportPlainText ExportFormat = "txt"
	ExportMarkdown  ExportFormat = "md"
	ExportWebNovel  ExportFormat = "webnovel"
)

// ExportBook renders a book and its ordered chapters into txt, md, or webnovel format.
func ExportBook(book *model.Book, chapters []*model.Chapter, format ExportFormat) string {
	var b strings.Builder
	switch format {
	case ExportMarkdown:
		fmt.Fprintf(&b, "# %s\n\n", book.Title)
		if book.Description != "" {
			fmt.Fprintf(&b, "> %s\n\n", book.Description)
		}
		for _, ch := range chapters {
			fmt.Fprintf(&b, "## %s\n\n%s\n\n", ch.Title, strings.TrimSpace(ch.Body))
		}
	case ExportWebNovel:
		fmt.Fprintf(&b, "%s\n\n", book.Title)
		for _, ch := range chapters {
			fmt.Fprintf(&b, "%s\n\n", ch.Title)
			for _, p := range splitParagraphs(ch.Body) {
				clean := strings.TrimSpace(strings.TrimLeft(p, "　 "))
				if clean != "" {
					fmt.Fprintf(&b, "　　%s\n\n", clean)
				}
			}
		}
	default: // ExportPlainText
		fmt.Fprintf(&b, "%s\n\n", book.Title)
		for _, ch := range chapters {
			fmt.Fprintf(&b, "%s\n\n%s\n\n", ch.Title, strings.TrimSpace(ch.Body))
		}
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func splitParagraphs(body string) []string {
	norm := strings.ReplaceAll(body, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	var out []string
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}
