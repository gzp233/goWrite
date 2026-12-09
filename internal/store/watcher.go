package store

import (
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Watcher watches workspace book folders for external Markdown/YAML changes,
// ignoring .cache/ and suppressing short-lived self-writes to prevent feedback loops.
type Watcher struct {
	w         *fsnotify.Watcher
	root      string
	onChange  func(path string)
	mu        sync.Mutex
	selfWrite map[string]time.Time
	stopCh    chan struct{}
	doneCh    chan struct{}
}

func StartWatcher(root string, onChange func(path string)) (*Watcher, error) {
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	w := &Watcher{
		w:         fw,
		root:      root,
		onChange:  onChange,
		selfWrite: make(map[string]time.Time),
		stopCh:    make(chan struct{}),
		doneCh:    make(chan struct{}),
	}
	if err := w.addTree(root); err != nil {
		_ = fw.Close()
		return nil, err
	}
	go w.loop()
	return w, nil
}

// MarkSelfWrite suppresses watcher callbacks for path for a short TTL window.
func (w *Watcher) MarkSelfWrite(path string) {
	if w == nil {
		return
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	w.mu.Lock()
	w.selfWrite[abs] = time.Now().Add(900 * time.Millisecond)
	w.mu.Unlock()
}

func (w *Watcher) isSuppressed(path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	now := time.Now()
	w.mu.Lock()
	defer w.mu.Unlock()
	for k, exp := range w.selfWrite {
		if now.After(exp) {
			delete(w.selfWrite, k)
		}
	}
	exp, ok := w.selfWrite[abs]
	return ok && now.Before(exp)
}

func (w *Watcher) addTree(dir string) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if shouldIgnorePath(path) {
				return filepath.SkipDir
			}
			return w.w.Add(path)
		}
		return nil
	})
}

func shouldIgnorePath(path string) bool {
	clean := filepath.ToSlash(path)
	return strings.Contains(clean, "/.cache") ||
		strings.HasSuffix(clean, "/.cache") ||
		strings.Contains(clean, "/.git") ||
		strings.Contains(clean, "/.trash") ||
		strings.HasSuffix(clean, ".tmp")
}

func (w *Watcher) loop() {
	defer close(w.doneCh)
	var timer *time.Timer
	var pendingMu sync.Mutex
	pending := make(map[string]struct{})

	flush := func() {
		pendingMu.Lock()
		paths := make([]string, 0, len(pending))
		for p := range pending {
			paths = append(paths, p)
		}
		clear(pending)
		pendingMu.Unlock()
		for _, p := range paths {
			if w.onChange != nil {
				w.onChange(p)
			}
		}
	}

	for {
		select {
		case <-w.stopCh:
			if timer != nil {
				timer.Stop()
			}
			return
		case ev, ok := <-w.w.Events:
			if !ok {
				return
			}
			if shouldIgnorePath(ev.Name) || w.isSuppressed(ev.Name) {
				continue
			}
			if ev.Has(fsnotify.Create) {
				_ = w.addTree(ev.Name)
			}
			if ev.Has(fsnotify.Write) || ev.Has(fsnotify.Create) || ev.Has(fsnotify.Rename) || ev.Has(fsnotify.Remove) {
				if strings.HasSuffix(ev.Name, ".md") || strings.HasSuffix(ev.Name, ".yaml") {
					pendingMu.Lock()
					pending[ev.Name] = struct{}{}
					if timer != nil {
						timer.Stop()
					}
					timer = time.AfterFunc(120*time.Millisecond, flush)
					pendingMu.Unlock()
				}
			}
		case _, ok := <-w.w.Errors:
			if !ok {
				return
			}
		}
	}
}

func (w *Watcher) Close() error {
	if w == nil {
		return nil
	}
	close(w.stopCh)
	err := w.w.Close()
	<-w.doneCh
	return err
}
