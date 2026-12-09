package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	_ "modernc.org/sqlite"
)

type SearchDocKind string

const (
	KindChapter       SearchDocKind = "chapter"
	KindCharacter     SearchDocKind = "character"
	KindWorld         SearchDocKind = "world"
	KindForeshadowing SearchDocKind = "foreshadowing"
)

type SearchResult struct {
	DocID   string
	BookDir string
	Kind    SearchDocKind
	Title   string
	Snippet string
}

// SQLiteIndex manages the rebuildable local FTS5 index at .cache/index.db
// using pure Go modernc.org/sqlite + Chinese Bigram pre-tokenization.
type SQLiteIndex struct {
	db *sql.DB
}

func OpenSQLiteIndex(dbPath string) (*SQLiteIndex, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}
	// WAL keeps the watcher goroutine's rebuilds from blocking UI reads, and a
	// busy timeout turns the occasional overlap into a short wait instead of a
	// "database is locked" error.
	dsn := dbPath + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// Serialize writes: modernc's driver handles one writer best.
	db.SetMaxOpenConns(4)
	idx := &SQLiteIndex{db: db}
	if err := idx.initSchema(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return idx, nil
}

func (idx *SQLiteIndex) Close() error {
	if idx == nil || idx.db == nil {
		return nil
	}
	return idx.db.Close()
}

func (idx *SQLiteIndex) initSchema() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS docs (
			doc_id TEXT PRIMARY KEY,
			book_dir TEXT NOT NULL,
			kind TEXT NOT NULL,
			title TEXT NOT NULL,
			raw_content TEXT NOT NULL,
			tokens TEXT NOT NULL
		);`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS docs_fts USING fts5(
			doc_id UNINDEXED,
			book_dir UNINDEXED,
			kind UNINDEXED,
			title,
			tokens,
			tokenize='unicode61'
		);`,
		`CREATE TABLE IF NOT EXISTS char_appearances (
			book_dir TEXT NOT NULL,
			chapter_id TEXT NOT NULL,
			character_id TEXT NOT NULL,
			PRIMARY KEY (book_dir, chapter_id, character_id)
		);`,
		`CREATE TABLE IF NOT EXISTS foreshadow_meta (
			book_dir TEXT NOT NULL,
			fs_id TEXT NOT NULL,
			status TEXT NOT NULL,
			title TEXT NOT NULL,
			PRIMARY KEY (book_dir, fs_id)
		);`,
	}
	for _, stmt := range stmts {
		if _, err := idx.db.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

// BigramTokenize splits CJK character runs into overlapping 2-char tokens (or 1-char
// if isolated), while preserving ASCII alphanumeric tokens for FTS5 unicode61.
func BigramTokenize(input string) string {
	var out []string
	var cjkRun []rune
	var asciiBuf strings.Builder

	flushCJK := func() {
		if len(cjkRun) == 0 {
			return
		}
		if len(cjkRun) == 1 {
			out = append(out, string(cjkRun[0]))
		} else {
			for i := 0; i < len(cjkRun)-1; i++ {
				out = append(out, string(cjkRun[i:i+2]))
			}
		}
		cjkRun = cjkRun[:0]
	}
	flushASCII := func() {
		if asciiBuf.Len() == 0 {
			return
		}
		out = append(out, strings.ToLower(asciiBuf.String()))
		asciiBuf.Reset()
	}

	for _, r := range input {
		switch {
		case unicode.Is(unicode.Han, r):
			flushASCII()
			cjkRun = append(cjkRun, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
			flushCJK()
			asciiBuf.WriteRune(r)
		default:
			flushCJK()
			flushASCII()
		}
	}
	flushCJK()
	flushASCII()
	return strings.Join(out, " ")
}

func (idx *SQLiteIndex) UpsertDoc(docID, bookDir string, kind SearchDocKind, title, rawContent string) error {
	tokens := BigramTokenize(title + " " + rawContent)
	tx, err := idx.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM docs WHERE doc_id = ?`, docID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM docs_fts WHERE doc_id = ?`, docID); err != nil {
		return err
	}
	if _, err := tx.Exec(
		`INSERT INTO docs(doc_id, book_dir, kind, title, raw_content, tokens) VALUES (?, ?, ?, ?, ?, ?)`,
		docID, bookDir, string(kind), title, rawContent, tokens,
	); err != nil {
		return err
	}
	if _, err := tx.Exec(
		`INSERT INTO docs_fts(doc_id, book_dir, kind, title, tokens) VALUES (?, ?, ?, ?, ?)`,
		docID, bookDir, string(kind), BigramTokenize(title), tokens,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// Rebuild clears and re-indexes an entire book from Markdown + YAML files.
func (idx *SQLiteIndex) Rebuild(repo *FSRepo, bookDir string) error {
	book, err := repo.LoadBook(bookDir)
	if err != nil {
		return err
	}
	if _, err := idx.db.Exec(`DELETE FROM docs WHERE book_dir = ?`, bookDir); err != nil {
		return err
	}
	if _, err := idx.db.Exec(`DELETE FROM docs_fts WHERE book_dir = ?`, bookDir); err != nil {
		return err
	}
	if _, err := idx.db.Exec(`DELETE FROM char_appearances WHERE book_dir = ?`, bookDir); err != nil {
		return err
	}
	if _, err := idx.db.Exec(`DELETE FROM foreshadow_meta WHERE book_dir = ?`, bookDir); err != nil {
		return err
	}

	chapters, err := repo.LoadChapters(book)
	if err != nil {
		return err
	}
	for _, ch := range chapters {
		content := ch.Summary + "\n" + ch.Body
		if err := idx.UpsertDoc(bookDir+":"+ch.ID, bookDir, KindChapter, ch.Title, content); err != nil {
			return err
		}
		for _, cid := range ch.Characters {
			_, _ = idx.db.Exec(
				`INSERT OR IGNORE INTO char_appearances(book_dir, chapter_id, character_id) VALUES (?, ?, ?)`,
				bookDir, ch.ID, cid,
			)
		}
	}

	chars, err := repo.LoadCharacters(bookDir)
	if err != nil {
		return err
	}
	for _, c := range chars {
		var sb strings.Builder
		sb.WriteString(c.Realm + " " + strings.Join(c.Weapons, " ") + " " + c.CurrentState + " " + c.Bio + " ")
		for _, st := range c.StateLog {
			sb.WriteString(st.ChapterID + " " + st.Label + " ")
		}
		if err := idx.UpsertDoc(bookDir+":char:"+c.ID, bookDir, KindCharacter, c.Name, sb.String()); err != nil {
			return err
		}
	}

	worlds, err := repo.LoadWorldEntries(bookDir)
	if err != nil {
		return err
	}
	for _, w := range worlds {
		if err := idx.UpsertDoc(bookDir+":world:"+w.ID, bookDir, KindWorld, w.Title, w.Category+" "+w.Content); err != nil {
			return err
		}
	}

	fss, err := repo.LoadForeshadowing(bookDir)
	if err != nil {
		return err
	}
	for _, f := range fss {
		if err := idx.UpsertDoc(bookDir+":fs:"+f.ID, bookDir, KindForeshadowing, f.Title, string(f.Status)+" "+f.Rule); err != nil {
			return err
		}
		_, _ = idx.db.Exec(
			`INSERT OR REPLACE INTO foreshadow_meta(book_dir, fs_id, status, title) VALUES (?, ?, ?, ?)`,
			bookDir, f.ID, string(f.Status), f.Title,
		)
	}
	return nil
}

// Search performs FTS5 bigram full-text search across indexed books.
func (idx *SQLiteIndex) Search(query string, limit int) ([]SearchResult, error) {
	if limit <= 0 {
		limit = 20
	}
	qTokens := strings.Fields(BigramTokenize(query))
	if len(qTokens) == 0 {
		return nil, nil
	}
	var quoted []string
	for _, tok := range qTokens {
		quoted = append(quoted, `"`+strings.ReplaceAll(tok, `"`, `""`)+`"`)
	}
	matchExpr := strings.Join(quoted, " AND ")

	rows, err := idx.db.Query(
		`SELECT f.doc_id, f.book_dir, f.kind, d.title, d.raw_content
		 FROM docs_fts f
		 JOIN docs d ON d.doc_id = f.doc_id
		 WHERE docs_fts MATCH ?
		 ORDER BY bm25(docs_fts)
		 LIMIT ?`,
		matchExpr, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("fts5 search %q: %w", matchExpr, err)
	}
	defer rows.Close()

	var results []SearchResult
	for rows.Next() {
		var r SearchResult
		var raw string
		var kindStr string
		if err := rows.Scan(&r.DocID, &r.BookDir, &kindStr, &r.Title, &raw); err != nil {
			return nil, err
		}
		r.Kind = SearchDocKind(kindStr)
		r.Snippet = makeSnippet(raw, query, 72)
		results = append(results, r)
	}
	return results, rows.Err()
}

func (idx *SQLiteIndex) CharacterAppearanceCount(bookDir, characterID string) (int, error) {
	var count int
	err := idx.db.QueryRow(
		`SELECT COUNT(*) FROM char_appearances WHERE book_dir = ? AND character_id = ?`,
		bookDir, characterID,
	).Scan(&count)
	return count, err
}

// DeleteDoc removes one document row and its FTS entry by doc_id.
func (idx *SQLiteIndex) DeleteDoc(docID string) error {
	tx, err := idx.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM docs WHERE doc_id = ?`, docID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM docs_fts WHERE doc_id = ?`, docID); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteBook drops every indexed row that belongs to bookDir.
func (idx *SQLiteIndex) DeleteBook(bookDir string) error {
	stmts := []string{
		`DELETE FROM docs WHERE book_dir = ?`,
		`DELETE FROM docs_fts WHERE book_dir = ?`,
		`DELETE FROM char_appearances WHERE book_dir = ?`,
		`DELETE FROM foreshadow_meta WHERE book_dir = ?`,
	}
	for _, stmt := range stmts {
		if _, err := idx.db.Exec(stmt, bookDir); err != nil {
			return err
		}
	}
	return nil
}

func makeSnippet(raw, query string, maxRunes int) string {
	clean := strings.Join(strings.Fields(raw), " ")
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	q := strings.TrimSpace(query)
	if q != "" {
		if idx := strings.Index(clean, q); idx >= 0 {
			prefixRunes := len([]rune(clean[:idx]))
			start := max(0, prefixRunes-16)
			end := min(len(runes), start+maxRunes)
			res := string(runes[start:end])
			if start > 0 {
				res = "..." + res
			}
			if end < len(runes) {
				res += "..."
			}
			return res
		}
	}
	return string(runes[:maxRunes]) + "..."
}
