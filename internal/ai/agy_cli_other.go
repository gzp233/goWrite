//go:build !windows

package ai

import "os/exec"

func configureCmdPlatform(_ *exec.Cmd) {}
