package updater

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const bundleIdentifier = "com.gzp233.gowrite"

func applicationTarget(exe string) (string, error) {
	macos := filepath.Dir(exe)
	contents := filepath.Dir(macos)
	bundle := filepath.Dir(contents)
	if !filepath.IsAbs(exe) || filepath.Base(macos) != "MacOS" ||
		filepath.Base(contents) != "Contents" || filepath.Ext(bundle) != ".app" {
		return "", errors.New("请从 GoWrite.app 使用自动更新")
	}
	if !isGoWriteBundle(context.Background(), bundle) {
		return "", errors.New("当前应用包不是 GoWrite")
	}
	return bundle, nil
}

func installationHelper(exe, _ string) (string, error) { return exe, nil }

func waitForAppExit(pid int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		err := unix.Kill(pid, 0)
		if errors.Is(err, unix.ESRCH) {
			return nil
		}
		if err != nil {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("等待旧版 GoWrite 退出超时")
}

func isGoWriteBundle(ctx context.Context, bundle string) bool {
	info, err := os.Lstat(bundle)
	if err != nil || !info.IsDir() {
		return false
	}
	output, err := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", "CFBundleIdentifier",
		"raw", "-o", "-", filepath.Join(bundle, "Contents", "Info.plist")).Output()
	return err == nil && strings.TrimSpace(string(output)) == bundleIdentifier
}

func installPackage(ctx context.Context, dmg, target, version string, reopen func(string) error) error {
	work, err := os.MkdirTemp(filepath.Dir(target), ".gowrite-update-")
	if err != nil {
		home, homeErr := os.UserHomeDir()
		if homeErr != nil {
			return errors.Join(err, homeErr)
		}
		target = filepath.Join(home, "Applications", "GoWrite.app")
		if mkErr := os.MkdirAll(filepath.Dir(target), 0o755); mkErr != nil {
			return errors.Join(err, mkErr)
		}
		work, err = os.MkdirTemp(filepath.Dir(target), ".gowrite-update-")
		if err != nil {
			return err
		}
	}
	backup := filepath.Join(work, "previous.app")
	mounted := false
	defer func() {
		if !mounted {
			cleanInstallWork(work, backup)
		}
	}()
	if _, err := os.Lstat(target); err == nil && !isGoWriteBundle(ctx, target) {
		return errors.New("安装目标已有其他应用，未替换")
	}

	mount := filepath.Join(work, "mounted")
	if err := os.Mkdir(mount, 0o700); err != nil {
		return err
	}
	if output, err := exec.CommandContext(ctx, "/usr/bin/hdiutil", "attach", "-readonly", "-nobrowse",
		"-mountpoint", mount, dmg).CombinedOutput(); err != nil {
		return fmt.Errorf("无法装载更新磁盘映像：%w %s", err, strings.TrimSpace(string(output)))
	}
	mounted = true
	detach := func() error {
		detachCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return exec.CommandContext(detachCtx, "/usr/bin/hdiutil", "detach", mount).Run()
	}
	defer func() {
		if mounted && detach() == nil {
			mounted = false
		}
	}()

	source := filepath.Join(mount, "GoWrite.app")
	if !isGoWriteBundle(ctx, source) {
		return errors.New("磁盘映像中没有有效的 GoWrite.app")
	}
	output, err := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", "CFBundleShortVersionString",
		"raw", "-o", "-", filepath.Join(source, "Contents", "Info.plist")).Output()
	if err != nil || strings.TrimSpace(string(output)) != strings.TrimPrefix(version, "v") {
		return errors.New("应用包版本与签名清单不一致")
	}
	staged := filepath.Join(work, "GoWrite.app")
	if output, err := exec.CommandContext(ctx, "/usr/bin/ditto", source, staged).CombinedOutput(); err != nil {
		return fmt.Errorf("无法复制更新应用：%w %s", err, strings.TrimSpace(string(output)))
	}
	if err := detach(); err != nil {
		return fmt.Errorf("无法卸载更新磁盘映像：%w", err)
	}
	mounted = false
	return replaceAndReopen(staged, target, backup, reopen)
}

func reopenApp(ctx context.Context, bundle string) error {
	return exec.CommandContext(ctx, "/usr/bin/open", "-n", bundle).Run()
}
