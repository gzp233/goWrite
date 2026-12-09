//go:build !darwin && !windows

package updater

import (
	"context"
	"errors"
	"time"
)

var errUnsupported = errors.New("此平台不支持自动安装更新")

func applicationTarget(string) (string, error)          { return "", errUnsupported }
func installationHelper(string, string) (string, error) { return "", errUnsupported }
func waitForAppExit(int, time.Duration) error           { return errUnsupported }
func installPackage(context.Context, string, string, string, func(string) error) error {
	return errUnsupported
}
func reopenApp(context.Context, string) error { return errUnsupported }
