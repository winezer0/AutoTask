//go:build !windows

package process

import (
	"syscall"
)

// setupProcessGroup 设置进程组 (Unix/Linux版本)
func (pe *ProcessExecutor) setupProcessGroup() {
	// Linux/Unix系统设置
	pe.cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
}
