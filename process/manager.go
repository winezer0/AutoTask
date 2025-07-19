package process

import (
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"autotask/logging"
)

// ProcessManager 进程管理器
type ProcessManager struct {
	mu        sync.RWMutex
	processes map[string]*ProcessExecutor
	logDir    string
}

// NewProcessManager 创建新的进程管理器
func NewProcessManager(logDir string) *ProcessManager {
	return &ProcessManager{
		processes: make(map[string]*ProcessExecutor),
		logDir:    logDir,
	}
}

// StartProcess 启动进程
func (pm *ProcessManager) StartProcess(taskID, command string, logOutput bool) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	// 检查进程是否已经存在
	if executor, exists := pm.processes[taskID]; exists {
		if executor.IsRunning() {
			return fmt.Errorf("任务 %s 的进程已经在运行", taskID)
		}
		// 清理旧的执行器
		delete(pm.processes, taskID)
	}

	// 创建新的进程执行器
	executor, err := NewProcessExecutor(command, logOutput, pm.logDir)
	if err != nil {
		return fmt.Errorf("创建进程执行器失败: %v", err)
	}

	// 启动进程
	if err := executor.Start(); err != nil {
		return fmt.Errorf("启动进程失败: %v", err)
	}

	// 保存执行器
	pm.processes[taskID] = executor
	
	logging.Infof("任务 %s 的进程已启动, PID: %d", taskID, executor.GetPID())
	return nil
}

// StopProcess 停止进程
func (pm *ProcessManager) StopProcess(taskID string) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	executor, exists := pm.processes[taskID]
	if !exists {
		return fmt.Errorf("任务 %s 的进程不存在", taskID)
	}

	if !executor.IsRunning() {
		// 进程已经停止，清理执行器
		delete(pm.processes, taskID)
		return nil
	}

	// 停止进程
	if err := executor.Stop(); err != nil {
		return fmt.Errorf("停止进程失败: %v", err)
	}

	// 清理执行器
	delete(pm.processes, taskID)
	
	logging.Infof("任务 %s 的进程已停止", taskID)
	return nil
}

// IsProcessRunning 检查进程是否在运行
func (pm *ProcessManager) IsProcessRunning(taskID string) bool {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	executor, exists := pm.processes[taskID]
	if !exists {
		return false
	}

	return executor.IsRunning()
}

// GetProcessInfo 获取进程信息
func (pm *ProcessManager) GetProcessInfo(taskID string) (map[string]interface{}, error) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	executor, exists := pm.processes[taskID]
	if !exists {
		return nil, fmt.Errorf("任务 %s 的进程不存在", taskID)
	}

	info := map[string]interface{}{
		"task_id":     taskID,
		"pid":         executor.GetPID(),
		"running":     executor.IsRunning(),
		"start_time":  executor.GetStartTime(),
		"duration":    executor.GetRunDuration(),
	}

	return info, nil
}

// GetAllProcessInfo 获取所有进程信息
func (pm *ProcessManager) GetAllProcessInfo() map[string]map[string]interface{} {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	result := make(map[string]map[string]interface{})
	
	for taskID, executor := range pm.processes {
		result[taskID] = map[string]interface{}{
			"task_id":     taskID,
			"pid":         executor.GetPID(),
			"running":     executor.IsRunning(),
			"start_time":  executor.GetStartTime(),
			"duration":    executor.GetRunDuration(),
		}
	}

	return result
}

// StopAllProcesses 停止所有进程
func (pm *ProcessManager) StopAllProcesses() error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	var errors []string
	
	for taskID, executor := range pm.processes {
		if executor.IsRunning() {
			if err := executor.Stop(); err != nil {
				errors = append(errors, fmt.Sprintf("停止任务 %s 失败: %v", taskID, err))
				continue
			}
			logging.Infof("任务 %s 的进程已停止", taskID)
		}
	}

	// 清理所有执行器
	pm.processes = make(map[string]*ProcessExecutor)

	if len(errors) > 0 {
		return fmt.Errorf("停止部分进程失败: %v", errors)
	}

	logging.Info("所有进程已停止")
	return nil
}

// CleanupFinishedProcesses 清理已结束的进程
func (pm *ProcessManager) CleanupFinishedProcesses() {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	var toDelete []string
	
	for taskID, executor := range pm.processes {
		if !executor.IsRunning() {
			toDelete = append(toDelete, taskID)
		}
	}

	for _, taskID := range toDelete {
		delete(pm.processes, taskID)
		logging.Debugf("清理已结束的进程: %s", taskID)
	}
}

// SetLogDir 设置日志目录
func (pm *ProcessManager) SetLogDir(logDir string) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.logDir = logDir
}

// GetLogDir 获取日志目录
func (pm *ProcessManager) GetLogDir() string {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	return pm.logDir
}

// GetProcessCount 获取进程数量
func (pm *ProcessManager) GetProcessCount() (int, int) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	total := len(pm.processes)
	running := 0
	
	for _, executor := range pm.processes {
		if executor.IsRunning() {
			running++
		}
	}

	return total, running
}

// RestartProcess 重启进程
func (pm *ProcessManager) RestartProcess(taskID, command string, logOutput bool) error {
	// 先停止进程
	if err := pm.StopProcess(taskID); err != nil {
		logging.Warnf("停止进程时出现错误: %v", err)
	}

	// 等待一小段时间确保进程完全停止
	time.Sleep(100 * time.Millisecond)

	// 重新启动进程
	return pm.StartProcess(taskID, command, logOutput)
}

// GetLogFilePath 获取任务的日志文件路径
func (pm *ProcessManager) GetLogFilePath(taskID, command string) string {
	if pm.logDir == "" {
		return ""
	}

	cmdName := filepath.Base(command)
	timestamp := time.Now().Format("20060102_150405")
	logFileName := fmt.Sprintf("%s_%s_%s.log", taskID, cmdName, timestamp)
	
	return filepath.Join(pm.logDir, logFileName)
}
