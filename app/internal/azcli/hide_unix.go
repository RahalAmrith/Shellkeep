//go:build !windows

package azcli

import "os/exec"

func hideWindow(*exec.Cmd) {}
