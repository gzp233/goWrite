package updater

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

func applicationTarget(exe string) (string, error) {
	if !filepath.IsAbs(exe) || filepath.Ext(exe) != ".exe" {
		return "", errors.New("无法定位当前 GoWrite")
	}
	if info, err := os.Lstat(exe); err != nil || !info.Mode().IsRegular() {
		return "", errors.New("当前 GoWrite 程序文件无效")
	}
	return exe, nil
}

func installationHelper(exe, work string) (string, error) {
	src, err := os.Open(exe)
	if err != nil {
		return "", err
	}
	defer src.Close()
	dest, err := os.CreateTemp(work, "installer-*.exe")
	if err != nil {
		return "", err
	}
	_, err = io.Copy(dest, src)
	if err := errors.Join(err, dest.Close()); err != nil {
		_ = os.Remove(dest.Name())
		return "", err
	}
	return dest.Name(), nil
}

func waitForAppExit(pid int, timeout time.Duration) error {
	process, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process)
	status, err := windows.WaitForSingleObject(process, uint32(timeout/time.Millisecond))
	if err != nil {
		return err
	}
	if status != windows.WAIT_OBJECT_0 {
		return errors.New("等待旧版 GoWrite 退出超时")
	}
	return nil
}

func installPackage(_ context.Context, archive, target, _ string, reopen func(string) error) error {
	work, err := os.MkdirTemp(filepath.Dir(target), ".gowrite-update-")
	if err != nil {
		return err
	}
	backup := filepath.Join(work, "previous.exe")
	defer cleanInstallWork(work, backup)
	staged := filepath.Join(work, "GoWrite.exe")
	if err := extractWindowsExecutable(archive, staged); err != nil {
		return fmt.Errorf("无法解包 Windows 更新：%w", err)
	}
	return replaceAndReopen(staged, target, backup, reopen)
}

func reopenApp(_ context.Context, exe string) error {
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
