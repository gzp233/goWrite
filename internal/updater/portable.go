package updater

import (
	"archive/zip"
	"errors"
	"io"
	"os"
)

func extractWindowsExecutable(archive, dest string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	var executable *zip.File
	for _, entry := range z.File {
		if entry.Name != "GoWrite.exe" {
			continue
		}
		if executable != nil || !entry.Mode().IsRegular() || entry.UncompressedSize64 > maxInstallerBytes {
			return errors.New("Windows 更新包中的程序文件无效")
		}
		executable = entry
	}
	if executable == nil {
		return errors.New("更新包中没有 GoWrite.exe")
	}
	in, err := executable.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o700)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(in, maxInstallerBytes+1))
	if err := errors.Join(err, out.Close()); err != nil {
		return err
	}
	if n == 0 || n > maxInstallerBytes {
		return errors.New("Windows 更新包超出大小限制")
	}
	return nil
}
