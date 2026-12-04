//go:build windows

package proc

import (
	"os/exec"
	"strconv"
	"syscall"
)

func hardenCommand(cmd *exec.Cmd) {
	hideWindow(cmd)
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
		hideWindow(kill)
		return kill.Run()
	}
}

const createNoWindow = 0x08000000

func hideWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	// HideWindow only asks the child not to show its window. CREATE_NO_WINDOW
	// also prevents a console from being allocated at all, which is what
	// actually stops the terminal flashes on Windows.
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}
