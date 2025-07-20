package process

import (
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"autotask/logging"
)

// SimpleProcessInfo 简化的进程信息
type SimpleProcessInfo struct {
	TaskID      string    `json:"task_id"`
	PID         int       `json:"pid"`
	ProcessName string    `json:"process_name"`
	StartTime   time.Time `json:"start_time"`
	IsLauncher  bool      `json:"is_launcher"`
}

// SimpleProcessManager 简化的进程管理器
type SimpleProcessManager struct {
	mu        sync.RWMutex
	processes map[string]*SimpleProcessInfo // taskID -> 主进程信息
	killer    *ProcessKiller                // 进程杀死器
}

// NewSimpleProcessManager 创建简化的进程管理器
func NewSimpleProcessManager() *SimpleProcessManager {
	return &SimpleProcessManager{
		processes: make(map[string]*SimpleProcessInfo),
		killer:    NewProcessKiller(),
	}
}

// RecordProcess 记录进程信息
func (spm *SimpleProcessManager) RecordProcess(taskID string, pid int, processName string, isLauncher bool) {
	spm.mu.Lock()
	defer spm.mu.Unlock()

	processInfo := &SimpleProcessInfo{
		TaskID:      taskID,
		PID:         pid,
		ProcessName: processName,
		StartTime:   time.Now(),
		IsLauncher:  isLauncher,
	}

	spm.processes[taskID] = processInfo

	if isLauncher {
		logging.Infof("记录启动器进程: 任务=%s, PID=%d, 进程名=%s", taskID, pid, processName)
	} else {
		logging.Infof("记录普通进程: 任务=%s, PID=%d, 进程名=%s", taskID, pid, processName)
	}
}

// KillProcess 杀死进程
func (spm *SimpleProcessManager) KillProcess(taskID string, childProcessNames []string) error {
	spm.mu.Lock()
	processInfo, exists := spm.processes[taskID]
	spm.mu.Unlock()

	if !exists {
		return fmt.Errorf("任务 %s 的进程信息不存在", taskID)
	}

	if processInfo.IsLauncher {
		// 启动器进程：通过子进程名查找和杀死
		return spm.killByChildProcessNames(taskID, childProcessNames)
	} else {
		// 普通进程：直接杀死PID
		return spm.killByPID(taskID, processInfo.PID)
	}
}

// killByPID 通过PID杀死进程
func (spm *SimpleProcessManager) killByPID(taskID string, pid int) error {
	logging.Infof("杀死普通进程: 任务=%s, PID=%d", taskID, pid)

	// 检查进程是否还在运行
	if !spm.killer.IsProcessRunning(pid) {
		logging.Infof("进程已经不存在: PID=%d", pid)
		spm.RemoveProcess(taskID)
		return nil
	}

	// 杀死进程
	if err := spm.killer.ForceKillPID(pid); err != nil {
		return fmt.Errorf("杀死进程失败: PID=%d, 错误=%v", pid, err)
	}

	spm.RemoveProcess(taskID)
	logging.Infof("成功杀死进程: 任务=%s, PID=%d", taskID, pid)
	return nil
}

// killByChildProcessNames 通过子进程名查找和杀死
func (spm *SimpleProcessManager) killByChildProcessNames(taskID string, childProcessNames []string) error {
	logging.Infof("杀死启动器进程的子进程: 任务=%s, 子进程名=%v", taskID, childProcessNames)

	if len(childProcessNames) == 0 {
		logging.Warnf("启动器进程没有指定子进程名: 任务=%s", taskID)
		spm.RemoveProcess(taskID)
		return nil
	}

	killedCount := 0
	var errors []string

	for _, processName := range childProcessNames {
		pids, err := spm.findProcessesByName(processName)
		if err != nil {
			logging.Warnf("查找进程失败: 进程名=%s, 错误=%v", processName, err)
			continue
		}

		for _, pid := range pids {
			if spm.killer.IsProcessRunning(pid) {
				if err := spm.killer.ForceKillPID(pid); err != nil {
					errors = append(errors, fmt.Sprintf("PID:%d(%s): %v", pid, processName, err))
				} else {
					killedCount++
					logging.Infof("成功杀死子进程: PID=%d, 进程名=%s", pid, processName)
				}
			}
		}
	}

	spm.RemoveProcess(taskID)

	if len(errors) > 0 {
		return fmt.Errorf("部分子进程杀死失败: %s", strings.Join(errors, "; "))
	}

	logging.Infof("启动器进程子进程清理完成: 任务=%s, 成功杀死=%d个", taskID, killedCount)
	return nil
}

// findProcessesByName 根据进程名查找PID
func (spm *SimpleProcessManager) findProcessesByName(processName string) ([]int, error) {
	var pids []int

	if runtime.GOOS == "windows" {
		// Windows: 使用tasklist查找进程
		cmd := exec.Command("tasklist", "/FI", fmt.Sprintf("IMAGENAME eq %s", processName), "/FO", "CSV", "/NH")
		output, err := cmd.Output()
		if err != nil {
			return pids, err
		}

		lines := strings.Split(strings.TrimSpace(string(output)), "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line != "" && !strings.Contains(line, "No tasks") {
				fields := strings.Split(line, ",")
				if len(fields) >= 2 {
					pidStr := strings.Trim(fields[1], "\"")
					if pid, err := strconv.Atoi(pidStr); err == nil && pid > 0 {
						pids = append(pids, pid)
					}
				}
			}
		}
	} else {
		// Linux/Unix: 使用pgrep查找进程
		cmd := exec.Command("pgrep", processName)
		output, err := cmd.Output()
		if err != nil {
			return pids, err
		}

		lines := strings.Split(strings.TrimSpace(string(output)), "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line != "" {
				if pid, err := strconv.Atoi(line); err == nil && pid > 0 {
					pids = append(pids, pid)
				}
			}
		}
	}

	return pids, nil
}

// RemoveProcess 移除进程记录
func (spm *SimpleProcessManager) RemoveProcess(taskID string) {
	spm.mu.Lock()
	defer spm.mu.Unlock()

	if processInfo, exists := spm.processes[taskID]; exists {
		logging.Debugf("移除进程记录: 任务=%s, PID=%d", taskID, processInfo.PID)
		delete(spm.processes, taskID)
	}
}

// IsProcessRunning 检查进程是否在运行
func (spm *SimpleProcessManager) IsProcessRunning(taskID string) bool {
	spm.mu.RLock()
	processInfo, exists := spm.processes[taskID]
	spm.mu.RUnlock()

	if !exists {
		return false
	}

	if processInfo.IsLauncher {
		// 启动器进程：检查是否有子进程在运行
		// 这里简化处理，认为启动器进程启动后就不再检查主进程状态
		return true
	} else {
		// 普通进程：检查PID是否还在运行
		return spm.killer.IsProcessRunning(processInfo.PID)
	}
}

// GetProcessInfo 获取进程信息
func (spm *SimpleProcessManager) GetProcessInfo(taskID string) (*SimpleProcessInfo, bool) {
	spm.mu.RLock()
	defer spm.mu.RUnlock()

	processInfo, exists := spm.processes[taskID]
	return processInfo, exists
}

// GetAllProcesses 获取所有进程信息
func (spm *SimpleProcessManager) GetAllProcesses() map[string]*SimpleProcessInfo {
	spm.mu.RLock()
	defer spm.mu.RUnlock()

	result := make(map[string]*SimpleProcessInfo)
	for taskID, processInfo := range spm.processes {
		result[taskID] = processInfo
	}
	return result
}
