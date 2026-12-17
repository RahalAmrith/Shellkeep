//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// hideWindow stops a console subprocess (kubelogin, kubectl, the kubelogin exec-credential
// diagnostic) from flashing a visible console window: this app has no console of its own, so
// Windows would otherwise allocate and briefly show one for every such subprocess. Same fix as
// internal/azcli's hideWindow, needed here too since these exec.Command calls are separate from
// the azcli package's own ExecRunner.
func hideWindow(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
