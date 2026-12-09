package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gzp233/goWrite/internal/store"
)

const installFlag = "--gowrite-install-update"
const proofFile = "manifest.json"

func CacheDir() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "GoWrite", "updates"), nil
}

// Installation can be approved only after the native quit sequence succeeds.
type Installation struct {
	approval *os.File
}

func StartInstallation(update *StagedUpdate) (*Installation, error) {
	if update == nil || !releaseTagPattern.MatchString(update.Version) ||
		!IsNewerVersion(update.Version, CurrentVersion) {
		return nil, errors.New("没有可安装的更新")
	}
	staging, err := CacheDir()
	if err != nil {
		return nil, err
	}
	work := filepath.Dir(update.file)
	asset := filepath.Base(update.file)
	if !validDownloadPath(staging, work, asset) {
		return nil, errors.New("更新包缓存路径无效")
	}
	original, err := os.Executable()
	if err != nil {
		return nil, err
	}
	original, err = filepath.EvalSymlinks(original)
	if err != nil {
		return nil, err
	}
	if _, err := applicationTarget(original); err != nil {
		return nil, err
	}
	if _, err := update.proof.expectedSHA256(update.Version, asset, pinnedPublicKey()); err != nil {
		return nil, err
	}

	root, err := os.OpenRoot(work)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := json.Marshal(update.proof)
	if err != nil {
		return nil, err
	}
	if err := store.WriteRootAtomic(root, proofFile, data, nil); err != nil {
		return nil, err
	}
	helper, err := installationHelper(original, work)
	if err != nil {
		return nil, err
	}
	read, write, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer read.Close()
	cmd := exec.Command(helper, installFlag, strconv.Itoa(os.Getpid()), original, work, asset, update.Version)
	cmd.Stdin = read
	cmd.Dir = work
	if err := cmd.Start(); err != nil {
		write.Close()
		if helper != original {
			_ = os.Remove(helper)
		}
		return nil, err
	}
	go func() {
		_ = cmd.Wait()
		if helper != original {
			_ = os.Remove(helper)
		}
	}()
	return &Installation{approval: write}, nil
}

func validDownloadPath(cache, work, asset string) bool {
	dir := filepath.Base(work)
	return filepath.Dir(work) == cache && store.ValidComponent(dir) &&
		strings.HasPrefix(dir, "download-") && store.ValidComponent(asset) &&
		installablePackage(runtime.GOOS, strings.ToLower(asset))
}

// Approve allows the helper to proceed once the app process has exited.
func (i *Installation) Approve() error {
	_, err := i.approval.Write([]byte{1})
	return errors.Join(err, i.approval.Close())
}

func (i *Installation) Cancel() { _ = i.approval.Close() }

// RunInstallHelper handles the dedicated worker mode before UI initialization.
func RunInstallHelper(args []string) bool {
	if len(args) == 0 || args[0] != installFlag {
		return false
	}
	if len(args) != 6 {
		return true
	}
	var approved [1]byte
	if _, err := io.ReadFull(os.Stdin, approved[:]); err != nil || approved[0] != 1 {
		return true
	}
	pid, err := strconv.Atoi(args[1])
	if err != nil || pid <= 0 || pid == os.Getpid() {
		return true
	}
	original, work, asset, version := args[2], args[3], args[4], args[5]
	cache, err := CacheDir()
	if err != nil || !validDownloadPath(cache, work, asset) ||
		!releaseTagPattern.MatchString(version) || !IsNewerVersion(version, CurrentVersion) {
		return true
	}
	oldTarget, err := applicationTarget(original)
	if err != nil {
		return true
	}
	if err := waitForAppExit(pid, time.Minute); err != nil {
		_ = writeInstallResult(cache, installResult{Version: version, Error: err.Error()})
		return true
	}
	result := installResult{Version: version}
	if runtime.GOOS == "windows" {
		result.WorkerPID = os.Getpid()
		result.Work = filepath.Base(work)
		result.Helper = filepath.Base(os.Args[0])
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	// Files may have changed while the confirmation dialog was open.
	err = verifyStagedPackage(work, asset, version)
	if err == nil {
		err = installPackage(ctx, filepath.Join(work, asset), oldTarget, version, func(target string) error {
			_ = writeInstallResult(cache, result)
			return reopenApp(ctx, target)
		})
	}
	if err != nil {
		result.Error = err.Error()
		_ = writeInstallResult(cache, result)
		_ = reopenApp(context.Background(), oldTarget)
	}
	// Windows may keep the helper executable mapped until this process exits.
	_ = os.Remove(filepath.Join(work, asset))
	_ = os.Remove(filepath.Join(work, proofFile))
	_ = os.Remove(work)
	return true
}

func verifyStagedPackage(work, asset, version string) error {
	root, err := os.OpenRoot(work)
	if err != nil {
		return err
	}
	defer root.Close()
	raw, err := store.ReadRootRegular(root, proofFile, 2<<20)
	if err != nil {
		return err
	}
	var proof manifestProof
	if err := json.Unmarshal(raw, &proof); err != nil {
		return err
	}
	expected, err := proof.expectedSHA256(version, asset, pinnedPublicKey())
	if err != nil {
		return err
	}
	info, err := root.Lstat(asset)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > maxInstallerBytes {
		return errors.New("更新包文件无效")
	}
	f, err := root.Open(asset)
	if err != nil {
		return err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return errors.New("更新包文件在打开前已改变")
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxInstallerBytes+1))
	if err != nil {
		return err
	}
	if n > maxInstallerBytes || hex.EncodeToString(h.Sum(nil)) != expected {
		return errors.New("更新包内容已改变，无法安装")
	}
	return nil
}

// replaceAndReopen keeps the previous installation until the new one has
// been handed off successfully to the OS. Work and target share a volume.
func replaceAndReopen(staged, target, backup string, reopen func(string) error) error {
	_, err := os.Lstat(target)
	hadPrevious := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if hadPrevious {
		if err := os.Rename(target, backup); err != nil {
			return err
		}
	}
	if err := os.Rename(staged, target); err != nil {
		if hadPrevious {
			err = errors.Join(err, os.Rename(backup, target))
		}
		return err
	}
	if err := reopen(target); err != nil {
		if moveErr := os.Rename(target, staged); moveErr != nil {
			return errors.Join(err, moveErr)
		}
		if hadPrevious {
			err = errors.Join(err, os.Rename(backup, target))
		}
		return err
	}
	_ = os.RemoveAll(backup)
	return nil
}

func cleanInstallWork(work, backup string) {
	// A failed rollback must leave the previous installation available.
	if _, err := os.Lstat(backup); errors.Is(err, os.ErrNotExist) {
		_ = os.RemoveAll(work)
	}
}

type installResult struct {
	Version   string
	Error     string
	Work      string
	Helper    string
	WorkerPID int
}

func writeInstallResult(cache string, result installResult) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(cache)
	if err != nil {
		return err
	}
	defer root.Close()
	return store.WriteRootAtomic(root, "install-result.json", raw, nil)
}

func TakeInstallStatus() string {
	cache, err := CacheDir()
	if err != nil {
		return ""
	}
	root, err := os.OpenRoot(cache)
	if err != nil {
		return ""
	}
	defer root.Close()
	raw, err := store.ReadRootRegular(root, "install-result.json", 16<<10)
	if err != nil {
		return ""
	}
	_ = root.Remove("install-result.json")
	var result installResult
	if json.Unmarshal(raw, &result) != nil {
		return ""
	}
	if result.WorkerPID > 0 && store.ValidComponent(result.Work) && strings.HasPrefix(result.Work, "download-") &&
		store.ValidComponent(result.Helper) && strings.HasPrefix(result.Helper, "installer-") {
		go func() {
			if waitForAppExit(result.WorkerPID, 30*time.Second) == nil {
				dir := filepath.Join(cache, result.Work)
				if root, err := os.OpenRoot(cache); err == nil {
					_ = root.Remove(filepath.Join(result.Work, result.Helper))
					_ = root.Close()
				}
				_ = os.Remove(dir)
			}
		}()
	}
	if result.Error != "" {
		return "安装更新失败：" + result.Error
	}
	if result.Version == CurrentVersion {
		return fmt.Sprintf("已更新到 %s", result.Version)
	}
	return ""
}
