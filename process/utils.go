package process

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"autotask/logging"
)

// ProcessUtils 进程工具函数集合
type ProcessUtils struct{}

// NewProcessUtils 创建进程工具实例
func NewProcessUtils() *ProcessUtils {
	return &ProcessUtils{}
}

// IsProcessExists 检查进程是否存在（跨平台）
func (pu *ProcessUtils) IsProcessExists(pid int) bool {
	if pid <= 0 {
		return false
	}

	if runtime.GOOS == "windows" {
		return pu.isProcessExistsWindows(pid)
	} else {
		return pu.isProcessExistsUnix(pid)
	}
}

// isProcessExistsWindows Windows平台检查进程是否存在
func (pu *ProcessUtils) isProcessExistsWindows(pid int) bool {
	cmd := exec.Command("tasklist", "/FI", fmt.Sprintf("PID eq %d", pid), "/FO", "CSV")
	output, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(output), strconv.Itoa(pid))
}

// isProcessExistsUnix Unix/Linux平台检查进程是否存在
func (pu *ProcessUtils) isProcessExistsUnix(pid int) bool {
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = process.Signal(syscall.Signal(0))
	return err == nil
}

// KillProcess 跨平台杀死进程
func (pu *ProcessUtils) KillProcess(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("无效的PID: %d", pid)
	}

	if !pu.IsProcessExists(pid) {
		return nil // 进程已经不存在
	}

	if runtime.GOOS == "windows" {
		return pu.killProcessWindows(pid)
	} else {
		return pu.killProcessUnix(pid)
	}
}

// killProcessWindows Windows平台杀死进程
func (pu *ProcessUtils) killProcessWindows(pid int) error {
	// 方法1: taskkill /F
	cmd := exec.Command("taskkill", "/F", "/PID", strconv.Itoa(pid))
	if err := cmd.Run(); err == nil {
		return nil
	}

	// 方法2: wmic
	cmd = exec.Command("wmic", "process", "where", fmt.Sprintf("ProcessId=%d", pid), "delete")
	if err := cmd.Run(); err == nil {
		return nil
	}

	// 方法3: Go标准方法
	process, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return process.Kill()
}

// killProcessUnix Unix/Linux平台杀死进程
func (pu *ProcessUtils) killProcessUnix(pid int) error {
	// 方法1: SIGKILL信号
	process, err := os.FindProcess(pid)
	if err != nil {
		return err
	}

	if err := process.Signal(syscall.SIGKILL); err == nil {
		return nil
	}

	// 方法2: kill命令
	cmd := exec.Command("kill", "-9", strconv.Itoa(pid))
	return cmd.Run()
}

// ParseCommand 解析命令字符串（跨平台）
func (pu *ProcessUtils) ParseCommand(command string) (*exec.Cmd, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return nil, fmt.Errorf("命令不能为空")
	}

	var cmd *exec.Cmd

	if runtime.GOOS == "windows" {
		// Windows系统
		if strings.Contains(command, " ") {
			parts := strings.Fields(command)
			if len(parts) > 1 {
				cmd = exec.Command(parts[0], parts[1:]...)
			} else {
				cmd = exec.Command(parts[0])
			}
		} else {
			cmd = exec.Command(command)
		}
	} else {
		// Unix/Linux系统
		cmd = exec.Command("sh", "-c", command)
	}

	return cmd, nil
}

// CreateLogFile 创建日志文件
func (pu *ProcessUtils) CreateLogFile(logDir, command string) (*os.File, error) {
	if logDir == "" {
		return nil, fmt.Errorf("日志目录不能为空")
	}

	// 确保日志目录存在
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return nil, fmt.Errorf("创建日志目录失败: %v", err)
	}

	// 生成日志文件名
	timestamp := time.Now().Format("20060102_150405")
	safeCommand := pu.sanitizeFilename(command)
	logFileName := fmt.Sprintf("%s_%s.log", safeCommand, timestamp)
	logFilePath := filepath.Join(logDir, logFileName)

	// 创建日志文件
	logFile, err := os.Create(logFilePath)
	if err != nil {
		return nil, fmt.Errorf("创建日志文件失败: %v", err)
	}

	return logFile, nil
}

// sanitizeFilename 清理文件名中的非法字符
func (pu *ProcessUtils) sanitizeFilename(filename string) string {
	// 移除或替换非法字符
	filename = strings.ReplaceAll(filename, " ", "_")
	filename = strings.ReplaceAll(filename, "/", "_")
	filename = strings.ReplaceAll(filename, "\\", "_")
	filename = strings.ReplaceAll(filename, ":", "_")
	filename = strings.ReplaceAll(filename, "*", "_")
	filename = strings.ReplaceAll(filename, "?", "_")
	filename = strings.ReplaceAll(filename, "\"", "_")
	filename = strings.ReplaceAll(filename, "<", "_")
	filename = strings.ReplaceAll(filename, ">", "_")
	filename = strings.ReplaceAll(filename, "|", "_")

	// 限制长度
	if len(filename) > 50 {
		filename = filename[:50]
	}

	return filename
}

// WaitForProcessExit 等待进程退出
func (pu *ProcessUtils) WaitForProcessExit(pid int, timeout time.Duration) bool {
	start := time.Now()
	for time.Since(start) < timeout {
		if !pu.IsProcessExists(pid) {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// GetProcessInfo 获取进程信息
func (pu *ProcessUtils) GetProcessInfo(pid int) map[string]interface{} {
	info := make(map[string]interface{})
	info["pid"] = pid
	info["exists"] = pu.IsProcessExists(pid)
	info["platform"] = runtime.GOOS

	if runtime.GOOS == "windows" {
		// Windows特定信息
		cmd := exec.Command("tasklist", "/FI", fmt.Sprintf("PID eq %d", pid), "/FO", "LIST")
		if output, err := cmd.Output(); err == nil {
			info["details"] = string(output)
		}
	} else {
		// Unix/Linux特定信息
		cmd := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "pid,ppid,cmd")
		if output, err := cmd.Output(); err == nil {
			info["details"] = string(output)
		}
	}

	return info
}

// IsProcessError 检查是否是进程相关的错误
func (pu *ProcessUtils) IsProcessError(err error) bool {
	if err == nil {
		return false
	}

	errStr := strings.ToLower(err.Error())
	processErrors := []string{
		"process already finished",
		"invalid argument",
		"no such process",
		"access denied",
		"operation not permitted",
	}

	for _, pe := range processErrors {
		if strings.Contains(errStr, pe) {
			return true
		}
	}

	return false
}

// LogProcessAction 记录进程操作日志
func (pu *ProcessUtils) LogProcessAction(action string, pid int, taskID string, err error) {
	if err != nil {
		logging.Errorf("进程操作失败: 动作=%s, 任务=%s, PID=%d, 错误=%v", action, taskID, pid, err)
	} else {
		logging.Infof("进程操作成功: 动作=%s, 任务=%s, PID=%d", action, taskID, pid)
	}
}
