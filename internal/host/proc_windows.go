//go:build windows

package host

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// isolatePluginConsole puts the plugin into its own console process group so a
// console Ctrl+C reaches only the Host. Plugins then stop on stdin EOF, which
// Host.Close coordinates, instead of dying mid-signal and being reported as
// failed instances.
func isolatePluginConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	// A GUI parent has no console for its console-mode plugins to inherit.
	if cp, _ := windows.GetConsoleCP(); cp == 0 {
		cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
	}
}
