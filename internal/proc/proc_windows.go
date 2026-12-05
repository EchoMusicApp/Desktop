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

func hideWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	// CREATE_NO_WINDOW: never allocate a console for the child. HideWindow alone
	// is ignored when Windows Terminal is the default terminal (Windows 11), which
	// makes a terminal window pop up for every ffmpeg / yt-dlp / taskkill call.
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}

const createNoWindow = 0x08000000
