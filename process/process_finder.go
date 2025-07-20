package process

import (
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ProcessFinder 进程查找器
type ProcessFinder struct{}

// NewProcessFinder 创建新的进程查找器
func NewProcessFinder() *ProcessFinder {
	return &ProcessFinder{}
}

// FindChildProcesses 查找子进程
func (pf *ProcessFinder) FindChildProcesses(parentPID int) []int {
	var childPIDs []int

	if runtime.GOOS == "windows" {
		// Windows: 使用wmic查找子进程
		cmd := exec.Command("wmic", "process", "where", fmt.Sprintf("ParentProcessId=%d", parentPID), "get", "ProcessId", "/format:value")
		if output, err := cmd.Output(); err == nil {
			lines := strings.Split(string(output), "\n")
			for _, line := range lines {
				if strings.HasPrefix(line, "ProcessId=") {
					pidStr := strings.TrimPrefix(line, "ProcessId=")
					pidStr = strings.TrimSpace(pidStr)
					if pid, err := strconv.Atoi(pidStr); err == nil && pid > 0 {
						childPIDs = append(childPIDs, pid)
					}
				}
			}
		}
	} else {
		// Linux/Unix: 使用ps命令查找子进程
		cmd := exec.Command("ps", "--ppid", strconv.Itoa(parentPID), "-o", "pid", "--no-headers")
		if output, err := cmd.Output(); err == nil {
			lines := strings.Split(strings.TrimSpace(string(output)), "\n")
			for _, line := range lines {
				line = strings.TrimSpace(line)
				if line != "" {
					if pid, err := strconv.Atoi(line); err == nil && pid > 0 {
						childPIDs = append(childPIDs, pid)
					}
				}
			}
		}
	}

	return childPIDs
}

// GetSystemProcessSnapshot 获取系统进程快照
func (pf *ProcessFinder) GetSystemProcessSnapshot() map[int]string {
	snapshot := make(map[int]string)

	if runtime.GOOS == "windows" {
		// Windows: 使用tasklist命令
		cmd := exec.Command("tasklist", "/FO", "CSV", "/NH")
		if output, err := cmd.Output(); err == nil {
			lines := strings.Split(string(output), "\n")
			for _, line := range lines {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				// 解析CSV格式: "进程名","PID","会话名","会话#","内存使用"
				fields := strings.Split(line, ",")
				if len(fields) >= 2 {
					processName := strings.Trim(fields[0], "\"")
					pidStr := strings.Trim(fields[1], "\"")
					if pid, err := strconv.Atoi(pidStr); err == nil {
						snapshot[pid] = processName
					}
				}
			}
		}
	} else {
		cmd := exec.Command("ps", "-eo", "pid,comm")
		if output, err := cmd.Output(); err == nil {
			lines := strings.Split(string(output), "\n")
			for _, line := range lines[1:] { // 跳过标题行
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					if pid, err := strconv.Atoi(fields[0]); err == nil {
						snapshot[pid] = fields[1]
					}
				}
			}
		}
	}

	return snapshot
}

// GetProcessStartTime 获取进程启动时间
func (pf *ProcessFinder) GetProcessStartTime(pid int) time.Time {
	if runtime.GOOS == "windows" {
		cmd := exec.Command("wmic", "process", "where", fmt.Sprintf("ProcessId=%d", pid), "get", "CreationDate", "/format:value")
		if output, err := cmd.Output(); err == nil {
			lines := strings.Split(string(output), "\n")
			for _, line := range lines {
				if strings.HasPrefix(line, "CreationDate=") {
					dateStr := strings.TrimPrefix(line, "CreationDate=")
					dateStr = strings.TrimSpace(dateStr)
					if len(dateStr) >= 14 {
						// Windows WMI时间格式: 20231220150530.123456+480
						if t, err := time.Parse("20060102150405", dateStr[:14]); err == nil {
							return t
						}
					}
				}
			}
		}
	} else {
		cmd := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "lstart=")
		if output, err := cmd.Output(); err == nil {
			startTimeStr := strings.TrimSpace(string(output))
			// 尝试解析不同的时间格式
			formats := []string{
				"Mon Jan 2 15:04:05 2006",
				"Mon Jan 2 15:04:05 MST 2006",
				"Jan 2 15:04:05 2006",
			}
			for _, format := range formats {
				if t, err := time.Parse(format, startTimeStr); err == nil {
					return t
				}
			}
		}
	}

	return time.Time{}
}

// GetProcessName 获取进程名
func (pf *ProcessFinder) GetProcessName(pid int) string {
	if runtime.GOOS == "windows" {
		cmd := exec.Command("tasklist", "/FI", fmt.Sprintf("PID eq %d", pid), "/FO", "CSV", "/NH")
		if output, err := cmd.Output(); err == nil {
			lines := strings.Split(string(output), "\n")
			for _, line := range lines {
				line = strings.TrimSpace(line)
				if line != "" {
					fields := strings.Split(line, ",")
					if len(fields) >= 1 {
						return strings.Trim(fields[0], "\"")
					}
				}
			}
		}
	} else {
		cmd := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "comm=")
		if output, err := cmd.Output(); err == nil {
			return strings.TrimSpace(string(output))
		}
	}

	return fmt.Sprintf("unknown_%d", pid)
}

// GetProcessCommandLine 获取进程命令行
func (pf *ProcessFinder) GetProcessCommandLine(pid int) string {
	if runtime.GOOS == "windows" {
		cmd := exec.Command("wmic", "process", "where", fmt.Sprintf("ProcessId=%d", pid), "get", "CommandLine", "/format:value")
		if output, err := cmd.Output(); err == nil {
			lines := strings.Split(string(output), "\n")
			for _, line := range lines {
				if strings.HasPrefix(line, "CommandLine=") {
					cmdLine := strings.TrimPrefix(line, "CommandLine=")
					return strings.TrimSpace(cmdLine)
				}
			}
		}
	} else {
		cmd := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "args=")
		if output, err := cmd.Output(); err == nil {
			return strings.TrimSpace(string(output))
		}
	}

	return ""
}

// FindAllDescendantProcesses 递归查找所有后代进程
func (pf *ProcessFinder) FindAllDescendantProcesses(originalParentPID int, processName string, initialSnapshot map[int]string) []int {
	var allDescendants []int

	// 方法1: 查找直接子进程
	directChildren := pf.FindChildProcesses(originalParentPID)
	allDescendants = append(allDescendants, directChildren...)

	// 方法2: 递归查找孙子进程
	for _, childPID := range directChildren {
		grandChildren := pf.FindChildProcesses(childPID)
		allDescendants = append(allDescendants, grandChildren...)

		// 递归查找更深层的后代（限制深度为3层）
		for _, grandChildPID := range grandChildren {
			greatGrandChildren := pf.FindChildProcesses(grandChildPID)
			allDescendants = append(allDescendants, greatGrandChildren...)
		}
	}

	// 去重
	return pf.RemoveDuplicatePIDs(allDescendants)
}

// RemoveDuplicatePIDs 去除重复的PID
func (pf *ProcessFinder) RemoveDuplicatePIDs(pids []int) []int {
	seen := make(map[int]bool)
	var result []int

	for _, pid := range pids {
		if !seen[pid] {
			seen[pid] = true
			result = append(result, pid)
		}
	}

	return result
}

// FindProcessesByName 通过进程名查找进程
func (pf *ProcessFinder) FindProcessesByName(processPattern string) ([]int, error) {
	var pids []int

	// 使用tasklist命令查找匹配的进程
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("tasklist", "/FO", "CSV", "/NH")
	} else {
		cmd = exec.Command("ps", "-eo", "pid,comm")
	}

	output, err := cmd.Output()
	if err != nil {
		return pids, fmt.Errorf("执行命令失败: %v", err)
	}

	lines := strings.Split(string(output), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		var processName, pidStr string
		if runtime.GOOS == "windows" {
			// 解析CSV格式的输出: "ProcessName.exe","PID","Console","1","Memory"
			fields := strings.Split(line, ",")
			if len(fields) >= 2 {
				processName = strings.Trim(fields[0], "\"")
				pidStr = strings.Trim(fields[1], "\"")
			}
		} else {
			// 解析ps输出
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				pidStr = fields[0]
				processName = fields[1]
			}
		}

		if processName != "" && pidStr != "" {
			lowerProcessName := strings.ToLower(processName)
			// 检查是否匹配模式
			if strings.Contains(lowerProcessName, strings.ToLower(processPattern)) {
				if pid, err := strconv.Atoi(pidStr); err == nil {
					pids = append(pids, pid)
				}
			}
		}
	}

	return pids, nil
}
