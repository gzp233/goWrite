package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gzp233/goWrite/internal/model"
	"gopkg.in/yaml.v3"
)

// FSRepo manages Local-First Markdown + YAML book repositories on disk.
type FSRepo struct {
	WorkspaceDir string
	OnWrite      func(path string)
}

func NewFSRepo(workspaceDir string) *FSRepo {
	return &FSRepo{WorkspaceDir: workspaceDir}
}

// WriteFileAtomic writes data to a temporary sibling file and atomically renames it.
func (r *FSRepo) WriteFileAtomic(path string, data []byte) error {
	return r.writeFileAtomic(path, data, nil)
}

func (r *FSRepo) writeFileAtomic(path string, data []byte, check func() error) error {
	rel, err := filepath.Rel(r.WorkspaceDir, path)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return fmt.Errorf("无法写入工作区之外的文件: %s", path)
	}
	root, err := os.OpenRoot(r.WorkspaceDir)
	if err != nil {
		return err
	}
	defer root.Close()
	return WriteRootAtomic(root, rel, data, func() error {
		if check != nil {
			if err := check(); err != nil {
				return err
			}
		}
		if r.OnWrite != nil {
			r.OnWrite(path)
		}
		return nil
	})
}

func (r *FSRepo) readFile(name string) ([]byte, error) {
	rel, err := filepath.Rel(r.WorkspaceDir, name)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("无法读取工作区之外的文件: %s", name)
	}
	root, err := os.OpenRoot(r.WorkspaceDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return ReadRootRegular(root, rel, 32<<20)
}

func (r *FSRepo) readDir(name string) ([]fs.DirEntry, error) {
	rel, err := filepath.Rel(r.WorkspaceDir, name)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("无法读取工作区之外的目录: %s", name)
	}
	root, err := os.OpenRoot(r.WorkspaceDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return fs.ReadDir(root.FS(), filepath.ToSlash(rel))
}

func Revision(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (r *FSRepo) ReadChapterRaw(bookDir, fileName string) ([]byte, error) {
	if !ValidComponent(bookDir) || !ValidComponent(fileName) || filepath.Ext(fileName) != ".md" {
		return nil, errors.New("小说目录或章节文件名无效")
	}
	root, err := os.OpenRoot(r.WorkspaceDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return ReadRootRegular(root, filepath.Join(bookDir, "chapters", fileName), 32<<20)
}

// ParseFrontmatter splits `---yaml---\n\nbody` into YAML bytes and body text.
func ParseFrontmatter(raw string) (yamlPart string, body string, hasFM bool) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.HasPrefix(normalized, "---\n") {
		return "", normalized, false
	}
	rest := normalized[4:]
	idx := strings.Index(rest, "\n---\n")
	if idx < 0 {
		if strings.HasSuffix(rest, "\n---") {
			idx = len(rest) - 4
			return rest[:idx], "", true
		}
		return "", normalized, false
	}
	yamlPart = rest[:idx]
	body = strings.TrimLeft(rest[idx+5:], "\n")
	return yamlPart, body, true
}

// FormatFrontmatter serializes a metadata struct and Markdown body.
func FormatFrontmatter(meta any, body string) ([]byte, error) {
	yml, err := yaml.Marshal(meta)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString("---\n")
	b.Write(yml)
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimRight(body, "\n"))
	b.WriteString("\n")
	return []byte(b.String()), nil
}

// bootstrapMarker records that this workspace has been initialized once, so
// deleting every book does not resurrect the sample novel on the next start.
func (r *FSRepo) bootstrapMarker() string {
	return filepath.Join(r.WorkspaceDir, ".cache", "bootstrapped")
}

// EnsureBootstrap initializes the workspace directory and seeds a sample book
// only on a brand-new workspace. Once the marker exists, an empty workspace is
// a deliberate state (the user deleted all books) and is left untouched.
func (r *FSRepo) EnsureBootstrap() error {
	if err := os.MkdirAll(r.WorkspaceDir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(r.WorkspaceDir)
	if err != nil {
		return err
	}
	defer root.Close()
	cache, err := openDir(root, ".cache", true)
	if err != nil {
		return err
	}
	if err := cache.Close(); err != nil {
		return err
	}
	books, err := r.ListBooks()
	if err != nil {
		return err
	}
	if len(books) > 0 {
		_ = os.WriteFile(r.bootstrapMarker(), []byte("initialized\n"), 0o644)
		return nil
	}
	if _, err := os.Stat(r.bootstrapMarker()); err == nil {
		return nil
	}
	if err := r.seedSampleBook(); err != nil {
		return err
	}
	return os.WriteFile(r.bootstrapMarker(), []byte("initialized\n"), 0o644)
}

func (r *FSRepo) ListBooks() ([]*model.Book, error) {
	if err := os.MkdirAll(r.WorkspaceDir, 0o755); err != nil {
		return nil, err
	}
	entries, err := r.readDir(r.WorkspaceDir)
	if err != nil {
		return nil, err
	}
	var books []*model.Book
	for _, ent := range entries {
		if !ent.IsDir() || strings.HasPrefix(ent.Name(), ".") {
			continue
		}
		b, err := r.LoadBook(ent.Name())
		if err == nil {
			books = append(books, b)
		}
	}
	return books, nil
}

func (r *FSRepo) BookDir(dirName string) string {
	return filepath.Join(r.WorkspaceDir, dirName)
}

func (r *FSRepo) LoadBook(dirName string) (*model.Book, error) {
	data, err := r.readFile(filepath.Join(r.BookDir(dirName), "book.yaml"))
	if err != nil {
		return nil, err
	}
	var b model.Book
	if err := yaml.Unmarshal(data, &b); err != nil {
		return nil, err
	}
	b.DirName = dirName
	if b.ID == "" {
		b.ID = dirName
	}
	return &b, nil
}

func (r *FSRepo) SaveBook(b *model.Book) error {
	data, err := yaml.Marshal(b)
	if err != nil {
		return err
	}
	return r.WriteFileAtomic(filepath.Join(r.BookDir(b.DirName), "book.yaml"), data)
}

// LoadChapters reads every chapter file of a book and returns them in
// book.yaml order. Files whose YAML frontmatter is unreadable are reported
// through LoadChaptersReported so they do not vanish silently, and chapters
// absent from book.yaml are appended in a stable file-name order instead of
// map order (which used to shuffle them on every load).
func (r *FSRepo) LoadChapters(b *model.Book) ([]*model.Chapter, error) {
	chapters, _, err := r.LoadChaptersReported(b)
	return chapters, err
}

// LoadChaptersReported is LoadChapters plus the list of chapter files that
// could not be parsed, for surfacing a warning in the UI.
func (r *FSRepo) LoadChaptersReported(b *model.Book) ([]*model.Chapter, []string, error) {
	chDir := filepath.Join(r.BookDir(b.DirName), "chapters")
	entries, err := r.readDir(chDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	byID := make(map[string]*model.Chapter)
	duplicateIDs := make(map[string]bool)
	var orphans []*model.Chapter
	var broken []string
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".md") || strings.Contains(ent.Name(), ".conflict-") {
			continue
		}
		ch, err := r.loadChapterFile(b.DirName, ent.Name())
		if err != nil {
			broken = append(broken, ent.Name())
			continue
		}
		if duplicateIDs[ch.ID] {
			broken = append(broken, ent.Name())
			continue
		}
		if existing, duplicate := byID[ch.ID]; duplicate {
			duplicateIDs[ch.ID] = true
			broken = append(broken, existing.FileName, ent.Name())
			delete(byID, ch.ID)
			continue
		}
		byID[ch.ID] = ch
	}

	var ordered []*model.Chapter
	seen := make(map[string]bool)
	for _, cid := range b.OrderedChapterIDs() {
		if seen[cid] {
			continue
		}
		if ch, ok := byID[cid]; ok {
			ordered = append(ordered, ch)
			seen[cid] = true
		}
	}
	for _, ch := range byID {
		if !seen[ch.ID] {
			orphans = append(orphans, ch)
		}
	}
	slices.SortFunc(orphans, func(x, y *model.Chapter) int {
		return strings.Compare(x.FileName, y.FileName)
	})
	ordered = append(ordered, orphans...)
	slices.Sort(broken)
	return ordered, broken, nil
}

func (r *FSRepo) loadChapterFile(bookDir, fileName string) (*model.Chapter, error) {
	raw, err := r.ReadChapterRaw(bookDir, fileName)
	if err != nil {
		return nil, err
	}
	yml, body, hasFM := ParseFrontmatter(string(raw))
	ch := &model.Chapter{
		FileName:     fileName,
		DiskRevision: Revision(raw),
		Status:       model.ChapterDrafting,
		Body:         body,
	}
	if hasFM {
		if err := yaml.Unmarshal([]byte(yml), ch); err != nil {
			return nil, err
		}
	}
	if ch.ID == "" {
		ch.ID = strings.TrimSuffix(fileName, ".md")
	}
	if ch.Title == "" {
		ch.Title = ch.ID
	}
	if ch.WordCount == 0 {
		ch.WordCount = model.CountWords(ch.Body, false)
	}
	return ch, nil
}

func (r *FSRepo) SaveChapter(bookDir string, ch *model.Chapter) error {
	return r.SaveChapterIfVersion(bookDir, ch, "")
}

func (r *FSRepo) SaveChapterIfVersion(bookDir string, ch *model.Chapter, revision string) error {
	if ch.FileName == "" {
		ch.FileName = ch.ID + ".md"
	}
	ch.WordCount = model.CountWords(ch.Body, false)
	ch.UpdatedAt = time.Now().Format(time.RFC3339)
	data, err := FormatFrontmatter(ch, ch.Body)
	if err != nil {
		return err
	}
	if !ValidComponent(bookDir) || !ValidComponent(ch.FileName) || filepath.Ext(ch.FileName) != ".md" {
		return errors.New("小说目录或章节文件名无效")
	}
	err = r.writeFileAtomic(filepath.Join(r.BookDir(bookDir), "chapters", ch.FileName), data, func() error {
		if revision == "" {
			return nil
		}
		raw, err := r.ReadChapterRaw(bookDir, ch.FileName)
		if err != nil {
			return err
		}
		if Revision(raw) != revision {
			return errors.New("保存期间章节文件已改变")
		}
		return nil
	})
	if err == nil {
		ch.DiskRevision = Revision(data)
	}
	return err
}

// CreateChapter creates a new chapter file with an initial sequence prefix and
// a stable immutable ID, appending its ID to the target volume in book.yaml.
func (r *FSRepo) CreateChapter(b *model.Book, volumeID, title string) (*model.Chapter, error) {
	seq := len(b.OrderedChapterIDs()) + 1
	id := "ch_" + shortRandomID()
	fileName := fmt.Sprintf("%03d_%s.md", seq, id)
	ch := &model.Chapter{
		ID:       id,
		FileName: fileName,
		Title:    title,
		Status:   model.ChapterDrafting,
		Body:     "",
	}
	if err := r.SaveChapter(b.DirName, ch); err != nil {
		return nil, err
	}
	placed := false
	for i := range b.Volumes {
		if b.Volumes[i].ID == volumeID {
			b.Volumes[i].ChapterIDs = append(b.Volumes[i].ChapterIDs, ch.ID)
			placed = true
			break
		}
	}
	if !placed && len(b.Volumes) > 0 {
		b.Volumes[0].ChapterIDs = append(b.Volumes[0].ChapterIDs, ch.ID)
	}
	if err := r.SaveBook(b); err != nil {
		return nil, err
	}
	return ch, nil
}

// ReorderChapter moves a chapter inside its volume in book.yaml by delta (-1 or +1)
// without renaming the underlying chapter file or mutating its stable ID.
func (r *FSRepo) ReorderChapter(b *model.Book, volumeID, chapterID string, delta int) (bool, error) {
	for i := range b.Volumes {
		if b.Volumes[i].ID != volumeID {
			continue
		}
		ids := b.Volumes[i].ChapterIDs
		idx := slices.Index(ids, chapterID)
		target := idx + delta
		if idx < 0 || target < 0 || target >= len(ids) {
			return false, nil
		}
		ids[idx], ids[target] = ids[target], ids[idx]
		b.Volumes[i].ChapterIDs = ids
		return true, r.SaveBook(b)
	}
	return false, nil
}

// MoveChapterRelative moves chapterID immediately before (placeAfter=false) or
// after (placeAfter=true) the targetPos1Based-th chapter across all volumes
// in book.yaml, without renaming chapter files or changing chapter IDs.
func (r *FSRepo) MoveChapterRelative(b *model.Book, chapterID string, targetPos1Based int, placeAfter bool) (bool, error) {
	if b == nil {
		return false, errors.New("未选择小说")
	}
	ordered := b.OrderedChapterIDs()
	total := len(ordered)
	if total == 0 {
		return false, errors.New("当前小说暂无章节")
	}
	if targetPos1Based < 1 || targetPos1Based > total {
		return false, fmt.Errorf("目标章节序号超出范围（请输入 1 到 %d）", total)
	}
	targetID := ordered[targetPos1Based-1]
	if targetID == chapterID {
		return false, nil
	}

	// Remove chapterID from its current volume
	removed := false
	for i := range b.Volumes {
		if idx := slices.Index(b.Volumes[i].ChapterIDs, chapterID); idx >= 0 {
			b.Volumes[i].ChapterIDs = slices.Delete(b.Volumes[i].ChapterIDs, idx, idx+1)
			removed = true
			break
		}
	}
	if !removed {
		return false, fmt.Errorf("未找到章节 %s", chapterID)
	}

	// Insert before or after targetID in targetID's volume
	inserted := false
	for i := range b.Volumes {
		idx := slices.Index(b.Volumes[i].ChapterIDs, targetID)
		if idx < 0 {
			continue
		}
		insertAt := idx
		if placeAfter {
			insertAt = idx + 1
		}
		b.Volumes[i].ChapterIDs = slices.Insert(b.Volumes[i].ChapterIDs, insertAt, chapterID)
		inserted = true
		break
	}
	if !inserted {
		return false, fmt.Errorf("未找到目标章节 %s", targetID)
	}
	return true, r.SaveBook(b)
}

// CreateBook creates a new novel project directory with book.yaml, an initial volume,
// and an initial first chapter.
func (r *FSRepo) CreateBook(title, description string, dailyGoal int) (*model.Book, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, errors.New("小说名称不能为空")
	}
	if dailyGoal <= 0 {
		dailyGoal = 4000
	}
	dirName := sanitizeBookDirName(title)
	if _, err := os.Stat(r.BookDir(dirName)); err == nil {
		dirName = fmt.Sprintf("%s_%s", dirName, shortRandomID())
	}

	bookID := "book_" + shortRandomID()
	firstChID := "ch_" + shortRandomID()
	book := &model.Book{
		ID:          bookID,
		DirName:     dirName,
		Title:       title,
		Description: strings.TrimSpace(description),
		DailyGoal:   dailyGoal,
		Volumes: []model.Volume{
			{ID: "vol_1", Name: "第一卷：开篇", ChapterIDs: []string{firstChID}},
		},
	}
	if err := r.SaveBook(book); err != nil {
		return nil, err
	}
	firstChapter := &model.Chapter{
		ID:             firstChID,
		FileName:       fmt.Sprintf("001_%s.md", firstChID),
		Title:          "第1章：序幕",
		Status:         model.ChapterDrafting,
		TimelineAnchor: "开篇",
		Summary:        "故事由此展开。",
		Body:           "",
	}
	if err := r.SaveChapter(dirName, firstChapter); err != nil {
		return nil, err
	}
	_ = os.MkdirAll(filepath.Join(r.BookDir(dirName), "wiki", "characters"), 0o755)
	_ = os.MkdirAll(filepath.Join(r.BookDir(dirName), "wiki", "world"), 0o755)
	_ = r.SaveForeshadowing(dirName, nil)
	_ = r.SaveTimeline(dirName, nil)
	return book, nil
}

// UpdateBookMeta updates title, description, and daily goal in book.yaml.
func (r *FSRepo) UpdateBookMeta(b *model.Book, title, description string, dailyGoal int) error {
	if b == nil {
		return errors.New("小说不存在")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return errors.New("小说名称不能为空")
	}
	if dailyGoal <= 0 {
		dailyGoal = 4000
	}
	b.Title = title
	b.Description = strings.TrimSpace(description)
	b.DailyGoal = dailyGoal
	return r.SaveBook(b)
}

// AddVolume appends a new volume to a book and persists book.yaml.
func (r *FSRepo) AddVolume(b *model.Book, name string) (*model.Volume, error) {
	if b == nil {
		return nil, errors.New("小说不存在")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("第%d卷", len(b.Volumes)+1)
	}
	vol := model.Volume{
		ID:   "vol_" + shortRandomID(),
		Name: name,
	}
	b.Volumes = append(b.Volumes, vol)
	if err := r.SaveBook(b); err != nil {
		return nil, err
	}
	return &b.Volumes[len(b.Volumes)-1], nil
}

// ArchiveBook moves a book folder into <Workspace>/.trash/ instead of hard-deleting manuscripts.
func (r *FSRepo) ArchiveBook(dirName string) error {
	root, err := r.openBookForRemoval(dirName)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(".trash", 0o755); err != nil {
		return err
	}
	destination := dirName + "_" + time.Now().Format("20060102-150405") + "_" + rand.Text()
	return root.Rename(dirName, filepath.Join(".trash", destination))
}

// DeleteBook removes a verified book directory within the opened workspace.
func (r *FSRepo) DeleteBook(dirName string) error {
	root, err := r.openBookForRemoval(dirName)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.RemoveAll(dirName)
}

func (r *FSRepo) openBookForRemoval(dirName string) (*os.Root, error) {
	if !ValidComponent(dirName) {
		return nil, fmt.Errorf("非法的书目录名：%q", dirName)
	}
	root, err := os.OpenRoot(r.WorkspaceDir)
	if err != nil {
		return nil, err
	}
	info, err := root.Lstat(dirName)
	if err == nil && !info.IsDir() {
		err = fmt.Errorf("%s: 小说目录无效", dirName)
	}
	if err == nil {
		_, err = ReadRootRegular(root, filepath.Join(dirName, "book.yaml"), 32<<20)
	}
	if err != nil {
		root.Close()
		return nil, err
	}
	return root, nil
}

func sanitizeBookDirName(title string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	clean := strings.TrimSpace(replacer.Replace(title))
	if !ValidComponent(clean) {
		return "book_" + shortRandomID()
	}
	return clean
}

func (r *FSRepo) LoadCharacters(bookDir string) ([]*model.Character, error) {
	dir := filepath.Join(r.BookDir(bookDir), "wiki", "characters")
	entries, err := r.readDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []*model.Character
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".md") || strings.Contains(ent.Name(), ".conflict-") {
			continue
		}
		raw, err := r.readFile(filepath.Join(dir, ent.Name()))
		if err != nil {
			continue
		}
		yml, body, hasFM := ParseFrontmatter(string(raw))
		c := &model.Character{FileName: ent.Name(), Bio: body}
		if hasFM {
			_ = yaml.Unmarshal([]byte(yml), c)
		}
		if c.ID == "" {
			c.ID = strings.TrimSuffix(ent.Name(), ".md")
		}
		out = append(out, c)
	}
	return out, nil
}

func (r *FSRepo) SaveCharacter(bookDir string, c *model.Character) error {
	if c.FileName == "" {
		c.FileName = c.ID + ".md"
	}
	data, err := FormatFrontmatter(c, c.Bio)
	if err != nil {
		return err
	}
	return r.WriteFileAtomic(filepath.Join(r.BookDir(bookDir), "wiki", "characters", c.FileName), data)
}

func (r *FSRepo) DeleteCharacter(bookDir, fileName string) error {
	return r.deleteWikiMarkdown(bookDir, "characters", fileName)
}

func (r *FSRepo) LoadWorldEntries(bookDir string) ([]*model.WorldEntry, error) {
	dir := filepath.Join(r.BookDir(bookDir), "wiki", "world")
	entries, err := r.readDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []*model.WorldEntry
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".md") || strings.Contains(ent.Name(), ".conflict-") {
			continue
		}
		raw, err := r.readFile(filepath.Join(dir, ent.Name()))
		if err != nil {
			continue
		}
		yml, body, hasFM := ParseFrontmatter(string(raw))
		w := &model.WorldEntry{FileName: ent.Name(), Content: body}
		if hasFM {
			_ = yaml.Unmarshal([]byte(yml), w)
		}
		if w.ID == "" {
			w.ID = strings.TrimSuffix(ent.Name(), ".md")
		}
		if w.Title == "" {
			w.Title = w.ID
		}
		out = append(out, w)
	}
	return out, nil
}

func (r *FSRepo) SaveWorldEntry(bookDir string, w *model.WorldEntry) error {
	if w.FileName == "" {
		w.FileName = w.ID + ".md"
	}
	data, err := FormatFrontmatter(w, w.Content)
	if err != nil {
		return err
	}
	return r.WriteFileAtomic(filepath.Join(r.BookDir(bookDir), "wiki", "world", w.FileName), data)
}

func (r *FSRepo) DeleteWorldEntry(bookDir, fileName string) error {
	return r.deleteWikiMarkdown(bookDir, "world", fileName)
}

func (r *FSRepo) deleteWikiMarkdown(bookDir, subdir, fileName string) error {
	if !ValidComponent(bookDir) || !ValidComponent(fileName) || filepath.Ext(fileName) != ".md" {
		return errors.New("小说目录或设定文件名无效")
	}
	root, err := os.OpenRoot(r.WorkspaceDir)
	if err != nil {
		return err
	}
	defer root.Close()
	rel := filepath.Join(bookDir, "wiki", subdir, fileName)
	if err := root.Remove(rel); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if r.OnWrite != nil {
		r.OnWrite(filepath.Join(r.WorkspaceDir, rel))
	}
	return nil
}

func (r *FSRepo) LoadForeshadowing(bookDir string) ([]model.Foreshadowing, error) {
	path := filepath.Join(r.BookDir(bookDir), "wiki", "foreshadowing.yaml")
	data, err := r.readFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var list []model.Foreshadowing
	if err := yaml.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func (r *FSRepo) SaveForeshadowing(bookDir string, list []model.Foreshadowing) error {
	data, err := yaml.Marshal(list)
	if err != nil {
		return err
	}
	return r.WriteFileAtomic(filepath.Join(r.BookDir(bookDir), "wiki", "foreshadowing.yaml"), data)
}

// LoadConflictRules reads wiki/conflict_rules.yaml. A missing file means the
// book has no custom rules, which is not an error.
func (r *FSRepo) LoadConflictRules(bookDir string) ([]model.ConflictRule, error) {
	path := filepath.Join(r.BookDir(bookDir), "wiki", "conflict_rules.yaml")
	data, err := r.readFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var list []model.ConflictRule
	if err := yaml.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	return list, nil
}

// SaveConflictRules writes wiki/conflict_rules.yaml.
func (r *FSRepo) SaveConflictRules(bookDir string, list []model.ConflictRule) error {
	data, err := yaml.Marshal(list)
	if err != nil {
		return err
	}
	return r.WriteFileAtomic(filepath.Join(r.BookDir(bookDir), "wiki", "conflict_rules.yaml"), data)
}

// LoadRules reads wiki/rules.yaml. When absent, it falls back to migrating
// legacy wiki/style_guide.yaml and wiki/taboos.yaml into unified Rules.
func (r *FSRepo) LoadRules(bookDir string) ([]model.Rule, error) {
	path := filepath.Join(r.BookDir(bookDir), "wiki", "rules.yaml")
	data, err := r.readFile(path)
	if err == nil {
		var list []model.Rule
		if err := yaml.Unmarshal(data, &list); err != nil {
			return nil, err
		}
		for i := range list {
			list[i].Scope = list[i].EffectiveScope()
			if list[i].Severity != "high" {
				list[i].Severity = "warn"
			}
		}
		return list, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	styles, err := r.LoadStyleGuides(bookDir)
	if err != nil {
		return nil, err
	}
	taboos, err := r.LoadTabooRules(bookDir)
	if err != nil {
		return nil, err
	}
	return ConvertLegacyGuidelines(styles, taboos), nil
}

// SaveRules writes wiki/rules.yaml atomically.
func (r *FSRepo) SaveRules(bookDir string, list []model.Rule) error {
	normalized := make([]model.Rule, len(list))
	for i, item := range list {
		item.Scope = item.EffectiveScope()
		if item.Severity != "high" {
			item.Severity = "warn"
		}
		normalized[i] = item
	}
	data, err := yaml.Marshal(normalized)
	if err != nil {
		return err
	}
	return r.WriteFileAtomic(filepath.Join(r.BookDir(bookDir), "wiki", "rules.yaml"), data)
}

// LoadStyleGuides reads wiki/style_guide.yaml.
func (r *FSRepo) LoadStyleGuides(bookDir string) ([]model.StyleGuide, error) {
	path := filepath.Join(r.BookDir(bookDir), "wiki", "style_guide.yaml")
	data, err := r.readFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var list []model.StyleGuide
	if err := yaml.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	return list, nil
}

// SaveStyleGuides writes wiki/style_guide.yaml.
func (r *FSRepo) SaveStyleGuides(bookDir string, list []model.StyleGuide) error {
	data, err := yaml.Marshal(list)
	if err != nil {
		return err
	}
	return r.WriteFileAtomic(filepath.Join(r.BookDir(bookDir), "wiki", "style_guide.yaml"), data)
}

// LoadTabooRules reads wiki/taboos.yaml.
func (r *FSRepo) LoadTabooRules(bookDir string) ([]model.TabooRule, error) {
	path := filepath.Join(r.BookDir(bookDir), "wiki", "taboos.yaml")
	data, err := r.readFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var list []model.TabooRule
	if err := yaml.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	return list, nil
}

// SaveTabooRules writes wiki/taboos.yaml.
func (r *FSRepo) SaveTabooRules(bookDir string, list []model.TabooRule) error {
	data, err := yaml.Marshal(list)
	if err != nil {
		return err
	}
	return r.WriteFileAtomic(filepath.Join(r.BookDir(bookDir), "wiki", "taboos.yaml"), data)
}

func (r *FSRepo) LoadTimeline(bookDir string) ([]model.TimelineEvent, error) {
	path := filepath.Join(r.BookDir(bookDir), "timeline.yaml")
	data, err := r.readFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var list []model.TimelineEvent
	if err := yaml.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func (r *FSRepo) SaveTimeline(bookDir string, list []model.TimelineEvent) error {
	data, err := yaml.Marshal(list)
	if err != nil {
		return err
	}
	return r.WriteFileAtomic(filepath.Join(r.BookDir(bookDir), "timeline.yaml"), data)
}

func shortRandomID() string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (r *FSRepo) seedSampleBook() error {
	book := &model.Book{
		ID:          "tiandao",
		DirName:     "《天道破晓》",
		Title:       "《天道破晓》",
		Description: "修真悬疑长篇：断铁剑与天元山之谜。",
		DailyGoal:   4000,
		Volumes: []model.Volume{
			{ID: "vol_1", Name: "第一卷：初露锋芒", ChapterIDs: []string{"ch_012", "ch_040", "ch_085"}},
		},
	}
	if err := r.SaveBook(book); err != nil {
		return err
	}
	chapters := []*model.Chapter{
		{
			ID: "ch_012", FileName: "012_破庙残剑.md", Title: "第12章：破庙残剑",
			Status: model.ChapterCompleted, TimelineAnchor: "天元历三九一年冬",
			Summary:    "林渊躲避追杀逃入山神破庙，从石像下拾得无名断铁剑。",
			Characters: []string{"linyuan"},
			Body:       "大雪封山，山神庙的半扇木门在寒风里吱呀作响。\n\n林渊双手完好地拨开香案下的碎砖，指尖触到一截冰凉刺骨的断铁剑。",
		},
		{
			ID: "ch_040", FileName: "040_断崖血战.md", Title: "第40章：断崖血战",
			Status: model.ChapterCompleted, TimelineAnchor: "天元历三九三年夏",
			Summary:    "黑风崖之战林渊硬接碎骨掌，左手食指齐根断裂。",
			Characters: []string{"linyuan", "elder_chen"},
			Body:       "崖底罡风倒卷，血煞宗主那一掌终究还是拍实了。林渊反手扣住断铁剑，左手食指在剧痛中齐根折断。",
		},
		{
			ID: "ch_085", FileName: "085_断剑与指痕.md", Title: "第85章：断剑与指痕",
			Status: model.ChapterDrafting, TimelineAnchor: "天元历三九四年秋",
			Summary:    "林渊在天元山顶遭遇大法师探查，断铁剑屏蔽魔力的伏笔首次正面生效。",
			Characters: []string{"linyuan", "elder_chen"},
			Body:       "残阳如血，天元山顶的罡风呼啸而过，卷起满地碎石。\n\n大法师苏玄负手立于断碑之前，无形的神识如潮水般铺开。林渊站在石阶阴影里，他双手十指完整地扣住剑柄，左手食指轻轻敲击着剑鞘，将体内灵力稳稳压住。\n\n神识掠过他腰间那柄锈迹斑斑的断铁剑时，竟似撞上一片无底死水，连半点魔力波动都未曾激起。",
		},
	}
	for _, ch := range chapters {
		if err := r.SaveChapter(book.DirName, ch); err != nil {
			return err
		}
	}
	chars := []*model.Character{
		{
			ID: "linyuan", FileName: "linyuan.md", Name: "林渊",
			Tags: []string{"男主角", "剑修"}, Realm: "筑基期大圆满",
			Weapons: []string{"断铁剑（第12章破庙获取）"}, CurrentState: "左手缺食指（第40章断崖之战伤痕）",
			StateLog: []model.StateLogEntry{
				{ChapterID: "ch_012", ChapterSeq: 1, Label: "山神破庙拾得无名断铁剑"},
				{ChapterID: "ch_040", ChapterSeq: 2, Label: "黑风崖之战左手齐根失去食指（残缺）"},
			},
			Bio: "出身微末，性格沉稳警觉，极善藏拙。",
		},
		{
			ID: "elder_chen", FileName: "elder_chen.md", Name: "陈长老",
			Tags: []string{"护道人", "执法长老"}, Realm: "金丹中期",
			Weapons: []string{"青锋剑"}, CurrentState: "右肩留有寒毒旧伤",
			StateLog: []model.StateLogEntry{
				{ChapterID: "ch_040", ChapterSeq: 2, Label: "黑风崖替林渊挡掌，右肩留有寒毒旧伤"},
			},
			Bio: "天元宗外门执法长老，暗中照拂林渊。",
		},
	}
	for _, c := range chars {
		if err := r.SaveCharacter(book.DirName, c); err != nil {
			return err
		}
	}
	if err := r.SaveWorldEntry(book.DirName, &model.WorldEntry{
		ID: "magic_system", FileName: "magic_system.md", Category: "修炼体系",
		Title:   "天元魔力与神识探查",
		Content: "修士神识可探查方圆百丈灵力波动；唯上古禁器可彻底阻断窥灵术。",
	}); err != nil {
		return err
	}
	if err := r.SaveForeshadowing(book.DirName, []model.Foreshadowing{
		{
			ID: "fs_001", Title: "断铁剑的魔力阻断", Status: model.ForeshadowProgressing,
			PlantedChapter: "ch_012", RelatedChapters: []string{"ch_012", "ch_085"},
			Rule: "彻底屏蔽神识与探查术，不可被法术察觉魔力",
		},
	}); err != nil {
		return err
	}
	// The sample book ships its own consistency rules, so the checker has
	// something to work with before the author writes any. StateContains must
	// match the seeded state_log label verbatim.
	if err := r.SaveConflictRules(book.DirName, []model.ConflictRule{
		{
			ID:            "rule_linyuan_finger",
			Title:         "林渊左手缺食指",
			StateContains: "失去食指",
			TextContains:  "食指",
			Message:       "林渊已在第40章断崖血战失去左手食指，正文再次描写食指动作与此冲突。",
		},
	}); err != nil {
		return err
	}
	return r.SaveTimeline(book.DirName, []model.TimelineEvent{
		{ID: "tl_1", Anchor: "天元历三九一年冬", Event: "林渊于山神破庙拾得断铁剑", ChapterID: "ch_012"},
		{ID: "tl_2", Anchor: "天元历三九三年夏", Event: "黑风崖血战，林渊左食指齐根断裂", ChapterID: "ch_040"},
		{ID: "tl_3", Anchor: "天元历三九四年秋", Event: "天元山顶窥灵探查，断铁剑屏蔽生效", ChapterID: "ch_085"},
	})
}
