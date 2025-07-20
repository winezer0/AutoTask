package process

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"autotask/logging"
)

// ProcessKiller 进程杀死器
type ProcessKiller struct{}

// NewProcessKiller 创建新的进程杀死器
func NewProcessKiller() *ProcessKiller {
	return &ProcessKiller{}
}

// IsProcessRunning 检查进程是否还在运行
func (pk *ProcessKiller) IsProcessRunning(pid int) bool {
	if pid <= 0 {
		return false
	}

	if runtime.GOOS == "windows" {
		return pk.isProcessRunningWindows(pid)
	} else {
		return pk.isProcessRunningUnix(pid)
	}
}

// isProcessRunningWindows Windows平台检查进程是否运行
func (pk *ProcessKiller) isProcessRunningWindows(pid int) bool {
	// 方法1: 使用tasklist命令检查进程
	cmd := exec.Command("tasklist", "/FI", fmt.Sprintf("PID eq %d", pid), "/FO", "CSV", "/NH")
	output, err := cmd.Output()
	if err != nil {
		logging.Debugf("tasklist命令失败: PID=%d, 错误=%v", pid, err)
		// 如果tasklist失败，回退到方法2
		return pk.isProcessRunningWindowsFallback(pid)
	}

	outputStr := strings.TrimSpace(string(output))
	logging.Debugf("tasklist输出: PID=%d, 输出='%s'", pid, outputStr)

	// 检查输出是否包含实际的进程信息
	if outputStr == "" || strings.Contains(outputStr, "INFO: No tasks") {
		return false
	}

	// 检查输出是否包含PID
	pidStr := strconv.Itoa(pid)
	lines := strings.Split(outputStr, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" && strings.Contains(line, pidStr) {
			logging.Debugf("进程存在: PID=%d", pid)
			return true
		}
	}

	logging.Debugf("进程不存在: PID=%d", pid)
	return false
}

// isProcessRunningWindowsFallback Windows平台检查进程是否运行（回退方法）
func (pk *ProcessKiller) isProcessRunningWindowsFallback(pid int) bool {
	// 使用Go标准库的方法
	process, err := os.FindProcess(pid)
	if err != nil {
		logging.Debugf("FindProcess失败: PID=%d, 错误=%v", pid, err)
		return false
	}

	// 在Windows上，FindProcess总是成功，需要发送信号0来检查
	err = process.Signal(os.Signal(syscall.Signal(0)))
	if err != nil {
		logging.Debugf("进程信号检查失败: PID=%d, 错误=%v", pid, err)
		return false
	}

	logging.Debugf("进程存在(回退方法): PID=%d", pid)
	return true
}

// isProcessRunningUnix Unix/Linux平台检查进程是否运行
func (pk *ProcessKiller) isProcessRunningUnix(pid int) bool {
	// 使用kill -0检查进程是否存在
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}

	err = process.Signal(syscall.Signal(0))
	return err == nil
}

// ForceKillPID 强制杀死指定PID的进程
func (pk *ProcessKiller) ForceKillPID(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("无效的PID: %d", pid)
	}

	logging.Warnf("强制杀死进程: PID=%d", pid)

	// 先检查进程是否还在运行
	if !pk.IsProcessRunning(pid) {
		logging.Infof("进程已经不存在: PID=%d", pid)
		return nil
	}

	var err error
	if runtime.GOOS == "windows" {
		err = pk.forceKillWindows(pid)
	} else {
		err = pk.forceKillUnix(pid)
	}

	if err != nil {
		return fmt.Errorf("强制杀死进程失败: PID=%d, 错误=%v", pid, err)
	}

	// 验证进程是否真的被杀死了
	return pk.VerifyProcessKilled(pid)
}

// ForceKillPIDWithoutVerification 强制杀死进程但不进行验证（用于启动器进程）
func (pk *ProcessKiller) ForceKillPIDWithoutVerification(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("无效的PID: %d", pid)
	}

	logging.Warnf("强制杀死进程(无验证): PID=%d", pid)

	// 先检查进程是否还在运行
	if !pk.IsProcessRunning(pid) {
		logging.Infof("进程已经不存在: PID=%d", pid)
		return nil
	}

	var err error
	if runtime.GOOS == "windows" {
		err = pk.forceKillWindows(pid)
	} else {
		err = pk.forceKillUnix(pid)
	}

	if err != nil {
		return fmt.Errorf("强制杀死进程失败: PID=%d, 错误=%v", pid, err)
	}

	// 对于启动器进程，不进行验证，因为它们可能已经自然退出
	logging.Infof("进程杀死命令已发送: PID=%d", pid)
	return nil
}

// VerifyProcessKilled 验证进程是否真的被杀死了
func (pk *ProcessKiller) VerifyProcessKilled(pid int) error {
	maxRetries := 10
	retryInterval := 200 * time.Millisecond

	logging.Debugf("开始验证进程是否被杀死: PID=%d", pid)

	for i := 0; i < maxRetries; i++ {
		time.Sleep(retryInterval)

		if !pk.IsProcessRunning(pid) {
			logging.Infof("验证成功: 进程已被杀死, PID=%d, 耗时=%dms", pid, int((time.Duration(i+1) * retryInterval).Milliseconds()))
			return nil
		}

		logging.Debugf("验证第%d次: 进程仍在运行, PID=%d", i+1, pid)

		// 如果前几次验证失败，尝试更强力的终止方法
		if i == 3 || i == 6 {
			logging.Warnf("进程顽固存在，尝试更强力的终止方法: PID=%d", pid)
			if runtime.GOOS == "windows" {
				pk.forceKillWindowsAggressive(pid)
			} else {
				pk.forceKillUnixAggressive(pid)
			}
		}
	}

	return fmt.Errorf("验证失败: 进程在%d次尝试后仍然存在, PID=%d", maxRetries, pid)
}

// forceKillWindows Windows平台强制杀死进程
func (pk *ProcessKiller) forceKillWindows(pid int) error {
	// 方法1: 使用taskkill /F强制终止
	cmd := exec.Command("taskkill", "/F", "/PID", strconv.Itoa(pid))
	err := cmd.Run()
	if err == nil {
		return nil
	}

	logging.Debugf("taskkill失败: PID=%d, 错误=%v", pid, err)

	// 方法2: 使用wmic终止进程
	cmd = exec.Command("wmic", "process", "where", fmt.Sprintf("ProcessId=%d", pid), "delete")
	err = cmd.Run()
	if err == nil {
		return nil
	}

	logging.Debugf("wmic失败: PID=%d, 错误=%v", pid, err)

	// 方法3: 使用Go标准方法
	process, err := os.FindProcess(pid)
	if err != nil {
		return err
	}

	return process.Kill()
}

// forceKillUnix Unix/Linux平台强制杀死进程
func (pk *ProcessKiller) forceKillUnix(pid int) error {
	// 方法1: 发送SIGKILL信号
	process, err := os.FindProcess(pid)
	if err != nil {
		return err
	}

	err = process.Signal(syscall.SIGKILL)
	if err != nil {
		// 方法2: 使用kill命令
		cmd := exec.Command("kill", "-9", strconv.Itoa(pid))
		return cmd.Run()
	}

	return nil
}

// forceKillWindowsAggressive Windows平台更强力的进程终止方法
func (pk *ProcessKiller) forceKillWindowsAggressive(pid int) error {
	logging.Debugf("使用强力方法终止Windows进程: PID=%d", pid)

	// 方法1: 使用powershell Stop-Process
	cmd := exec.Command("powershell", "-Command", fmt.Sprintf("Stop-Process -Id %d -Force", pid))
	if err := cmd.Run(); err == nil {
		logging.Debugf("PowerShell Stop-Process成功: PID=%d", pid)
		return nil
	}

	// 方法2: 使用ntsd调试器终止进程（Windows特有）
	cmd = exec.Command("ntsd", "-c", "q", "-p", strconv.Itoa(pid))
	if err := cmd.Run(); err == nil {
		logging.Debugf("ntsd调试器终止成功: PID=%d", pid)
		return nil
	}

	// 方法3: 使用pskill工具（如果可用）
	cmd = exec.Command("pskill", "-f", strconv.Itoa(pid))
	if err := cmd.Run(); err == nil {
		logging.Debugf("pskill工具终止成功: PID=%d", pid)
		return nil
	}

	return fmt.Errorf("所有强力终止方法都失败了")
}

// forceKillUnixAggressive Unix/Linux平台更强力的进程终止方法
func (pk *ProcessKiller) forceKillUnixAggressive(pid int) error {
	logging.Debugf("使用强力方法终止Unix进程: PID=%d", pid)

	// 方法1: 发送SIGTERM然后SIGKILL
	process, err := os.FindProcess(pid)
	if err == nil {
		process.Signal(syscall.SIGTERM)
		time.Sleep(100 * time.Millisecond)
		process.Signal(syscall.SIGKILL)
		logging.Debugf("SIGTERM+SIGKILL信号发送成功: PID=%d", pid)
		return nil
	}

	// 方法2: 使用pkill命令
	cmd := exec.Command("pkill", "-9", "-f", strconv.Itoa(pid))
	if err := cmd.Run(); err == nil {
		logging.Debugf("pkill命令成功: PID=%d", pid)
		return nil
	}

	// 方法3: 使用killall命令
	cmd = exec.Command("killall", "-9", strconv.Itoa(pid))
	if err := cmd.Run(); err == nil {
		logging.Debugf("killall命令成功: PID=%d", pid)
		return nil
	}

	return fmt.Errorf("所有强力终止方法都失败了")
}

// LogProcessDetails 记录进程详细信息（用于调试）
func (pk *ProcessKiller) LogProcessDetails(pid int) {
	logging.Debugf("记录进程详细信息: PID=%d", pid)

	if runtime.GOOS == "windows" {
		// Windows: 使用tasklist获取详细信息
		cmd := exec.Command("tasklist", "/FI", fmt.Sprintf("PID eq %d", pid), "/FO", "LIST", "/V")
		if output, err := cmd.Output(); err == nil {
			logging.Debugf("进程详细信息 (PID=%d):\n%s", pid, string(output))
		}

		// 获取进程句柄信息
		cmd = exec.Command("handle", "-p", strconv.Itoa(pid))
		if output, err := cmd.Output(); err == nil {
			logging.Debugf("进程句柄信息 (PID=%d):\n%s", pid, string(output))
		}
	} else {
		// Unix/Linux: 使用ps获取详细信息
		cmd := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "pid,ppid,cmd,stat,time")
		if output, err := cmd.Output(); err == nil {
			logging.Debugf("进程详细信息 (PID=%d):\n%s", pid, string(output))
		}

		// 获取进程文件描述符信息
		cmd = exec.Command("lsof", "-p", strconv.Itoa(pid))
		if output, err := cmd.Output(); err == nil {
			logging.Debugf("进程文件描述符信息 (PID=%d):\n%s", pid, string(output))
		}
	}
}
