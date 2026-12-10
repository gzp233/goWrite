package sync

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func lockWorkspace(root *os.Root) (*os.File, error) {
	if err := root.MkdirAll(".cache", 0o700); err != nil {
		return nil, err
	}
	cache, err := root.Lstat(".cache")
	if err != nil {
		return nil, err
	}
	if !cache.IsDir() {
		return nil, errors.New("同步缓存必须是实际目录")
	}
	file, err := root.OpenFile(filepath.Join(".cache", "sync.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = errors.New("同步锁必须是普通文件")
	}
	if err != nil {
		file.Close()
		return nil, err
	}
	if err := tryFileLock(file); err != nil {
		file.Close()
		return nil, fmt.Errorf("当前工作区无法取得同步锁: %w", err)
	}
	return file, nil
}
