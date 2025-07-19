//go:build windows

package process

import (
	"syscall"
)

// setupProcessGroup 设置进程组 (Windows版本)
func (pe *ProcessExecutor) setupProcessGroup() {
	// Windows系统设置
	pe.cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP,
	}
}
