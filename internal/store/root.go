package store

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ValidComponent accepts one portable, visible filename component.
func ValidComponent(name string) bool {
	return name != "" && !strings.HasPrefix(name, ".") &&
		!strings.HasSuffix(name, ".") && !strings.HasSuffix(name, " ") &&
		!strings.ContainsAny(name, "/\\:*?\"<>|\x00") && filepath.IsLocal(name)
}

// OpenRootRegular opens a regular file without following symlinks.
func OpenRootRegular(root *os.Root, name string) (*os.File, error) {
	if err := checkRootParents(root, name); err != nil {
		return nil, err
	}
	before, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: 必须是普通文件", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		_ = f.Close()
		return nil, fmt.Errorf("%s: 文件在读取前改变", name)
	}
	return f, nil
}

// ReadRootRegular reads a regular file without following symlinks.
func ReadRootRegular(root *os.Root, name string, limit int64) ([]byte, error) {
	f, err := OpenRootRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if limit <= 0 {
		return io.ReadAll(f)
	}
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if opened.Size() > limit {
		return nil, fmt.Errorf("%s: 文件超过 %d 字节", name, limit)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: 文件超过 %d 字节", name, limit)
	}
	return data, err
}

// WriteRootAtomic creates an exclusive temporary sibling, then renames it
// through the same root. check runs after staging and immediately before rename.
func WriteRootAtomic(root *os.Root, name string, data []byte, check func() error) error {
	return WriteRootAtomicFrom(root, name, bytes.NewReader(data), check)
}

// WriteRootAtomicFrom streams into a temporary sibling before replacing name.
func WriteRootAtomicFrom(root *os.Root, name string, data io.Reader, check func() error) error {
	if err := checkRootParents(root, name); err != nil {
		return err
	}
	dir := filepath.Dir(name)
	if err := root.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".gowrite-"+rand.Text()+".tmp")
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, writeErr := io.Copy(f, data)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	if check != nil {
		if err := check(); err != nil {
			return err
		}
	}
	return root.Rename(tmp, name)
}

func checkRootParents(root *os.Root, name string) error {
	if !filepath.IsLocal(name) || filepath.Clean(name) != name {
		return fmt.Errorf("%s: 工作区路径无效", name)
	}
	current := "."
	for part := range strings.SplitSeq(filepath.Dir(name), string(filepath.Separator)) {
		if part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, err := root.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("%s: 必须是实际目录", current)
		}
	}
	return nil
}
