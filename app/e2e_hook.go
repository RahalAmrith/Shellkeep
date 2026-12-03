//go:build e2e

package main

import "os"

// Test builds only: opens (or creates) a throw-away vault in SHELLKEEP_DATA_DIR so UI automation can get past
// the password screen. NEVER compiled into the release binary.
func init() {
	e2eHook = func(e *Engine) {
		if os.Getenv("SHELLKEEP_DATA_DIR") == "" {
			return
		}
		p := e.DefaultVaultPath()
		if _, err := os.Stat(p); err == nil {
			e.Unlock(p, "e2e-sandbox-password")
		} else {
			e.Create(p, "e2e-sandbox-password")
		}
	}
}
