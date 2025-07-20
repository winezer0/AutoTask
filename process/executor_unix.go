//go:build !windows

package process

import (
	"fmt"
	"strings"
	"syscall"

	"autotask/logging"
)

// setupProcessGroup 设置进程组 (Unix/Linux版本)
func (pe *ProcessExecutor) setupProcessGroup() {
	// Linux/Unix系统设置
	pe.cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
}

// forceKillWindows Unix/Linux平台的进程终止方法（对应Windows版本）
func (pe *ProcessExecutor) forceKillWindows() error {
	if pe.cmd.Process == nil {
		return nil
	}

	pid := pe.cmd.Process.Pid
	logging.Warnf("Unix/Linux强制终止进程, PID: %d", pid)

	// 检查进程是否还存在
	if pe.cmd.ProcessState != nil && pe.cmd.ProcessState.Exited() {
		logging.Infof("进程已经退出, PID: %d", pid)
		return nil
	}

	// 方法1: 发送SIGTERM信号
	if err := pe.cmd.Process.Signal(syscall.SIGTERM); err == nil {
		logging.Infof("通过SIGTERM信号终止进程, PID: %d", pid)
		return nil
	}

	// 方法2: 使用Kill()方法发送SIGKILL
	err := pe.cmd.Process.Kill()
	if err != nil {
		// 如果进程已经不存在，不认为是错误
		if isProcessNotFoundError(err) {
			logging.Infof("进程已经结束, PID: %d", pid)
			return nil
		}
		return fmt.Errorf("强制终止进程失败: %v", err)
	}

	return nil
}

// isProcessNotFoundError 检查是否是进程不存在的错误 (Unix/Linux版本)
func isProcessNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	errStr := err.Error()
	return strings.Contains(errStr, "process already finished") ||
		strings.Contains(errStr, "invalid argument") ||
		strings.Contains(errStr, "no such process") ||
		strings.Contains(errStr, "operation not permitted")
}
