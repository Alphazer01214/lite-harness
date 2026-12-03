//go:build !windows

package host

import (
	"os/exec"
	"syscall"
)

// isolatePluginConsole keeps plugins out of the terminal's foreground process
// group so Ctrl+C reaches only the Host. Plugins then stop on stdin EOF, the
// same graceful path used on Windows.
func isolatePluginConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
