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
	mu         sync.RWMutex
	processes  map[string]*ProcessExecutor
	logDir     string
	pidManager *PIDManager
}

// NewProcessManager 创建新的进程管理器
func NewProcessManager(logDir string) *ProcessManager {
	return &ProcessManager{
		processes:  make(map[string]*ProcessExecutor),
		logDir:     logDir,
		pidManager: NewPIDManager(),
	}
}

// StartProcess 启动进程
func (pm *ProcessManager) StartProcess(taskID, command string, logOutput bool) error {
	return pm.StartProcessWithLauncher(taskID, command, logOutput, false)
}

// StartProcessWithLauncher 启动进程（带启动器标记）
func (pm *ProcessManager) StartProcessWithLauncher(taskID, command string, logOutput bool, isLauncher bool) error {
	return pm.StartProcessWithLauncherAndChildren(taskID, command, logOutput, isLauncher, nil)
}

// StartProcessWithLauncherAndChildren 启动进程（带启动器标记和子进程名）
func (pm *ProcessManager) StartProcessWithLauncherAndChildren(taskID, command string, logOutput bool, isLauncher bool, childProcessNames []string) error {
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

	// 如果命令为空，创建一个虚拟执行器用于管理子进程清理
	if command == "" {
		executor := NewEmptyProcessExecutor(taskID, pm.pidManager, childProcessNames)
		pm.processes[taskID] = executor
		logging.Infof("任务 %s 创建为空命令任务，将定时清理子进程: %v", taskID, childProcessNames)
		return nil
	}

	// 创建新的进程执行器
	executor, err := NewProcessExecutorWithLauncherAndChildren(command, logOutput, pm.logDir, taskID, pm.pidManager, isLauncher, childProcessNames)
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

// StopProcess 停止进程（包括所有子进程）
func (pm *ProcessManager) StopProcess(taskID string) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	executor, exists := pm.processes[taskID]
	if !exists {
		return fmt.Errorf("任务 %s 的进程不存在", taskID)
	}

	if !executor.IsRunning() {
		// 进程已经停止，但仍需要清理可能的子进程
		logging.Debugf("主进程已停止，检查并清理子进程: 任务=%s", taskID)
		if killErr := pm.pidManager.ForceKillAllTaskProcesses(taskID); killErr != nil {
			logging.Warnf("清理子进程失败: 任务=%s, 错误=%v", taskID, killErr)
		}
		delete(pm.processes, taskID)
		return nil
	}

	// 停止主进程
	if err := executor.Stop(); err != nil {
		logging.Warnf("停止主进程失败: 任务=%s, 错误=%v", taskID, err)
		// 即使主进程停止失败，也要尝试强制杀死所有进程
	}

	// 强制杀死所有子进程（包括主进程，如果还活着的话）
	logging.Infof("开始强制杀死任务的所有进程: 任务=%s", taskID)
	if killErr := pm.pidManager.ForceKillAllTaskProcesses(taskID); killErr != nil {
		logging.Errorf("强制杀死进程失败: 任务=%s, 错误=%v", taskID, killErr)
		// 即使杀死失败，也要清理执行器和PID记录
		delete(pm.processes, taskID)
		pm.pidManager.RemovePID(taskID) // 强制清理PID记录
		return fmt.Errorf("强制杀死进程失败: %v", killErr)
	}

	// 清理执行器和PID记录
	delete(pm.processes, taskID)
	pm.pidManager.RemovePID(taskID) // 清理PID记录

	logging.Infof("任务 %s 的所有进程已停止", taskID)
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
		"task_id":    taskID,
		"pid":        executor.GetPID(),
		"running":    executor.IsRunning(),
		"start_time": executor.GetStartTime(),
		"duration":   executor.GetRunDuration(),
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
			"task_id":    taskID,
			"pid":        executor.GetPID(),
			"running":    executor.IsRunning(),
			"start_time": executor.GetStartTime(),
			"duration":   executor.GetRunDuration(),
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

	// 验证所有进程是否真的被杀死了（不需要锁，因为我们已经持有锁了）
	logging.Infof("验证所有进程是否真的被杀死...")
	verifyResult := pm.verifyAllProcessesKilledNoLock()
	aliveCount := verifyResult["alive_count"].(int)

	// 如果有进程仍然存活或者之前有错误，尝试强制清理
	if len(errors) > 0 || aliveCount > 0 {
		logging.Warnf("发现%d个存活进程或有%d个停止错误，尝试强制清理", aliveCount, len(errors))
		if killErr := pm.forceKillAllRemainingProcessesNoLock(); killErr != nil {
			logging.Errorf("强制清理进程失败: %v", killErr)
			errors = append(errors, fmt.Sprintf("强制清理失败: %v", killErr))
		}
	}

	// 最终验证
	finalVerifyResult := pm.verifyAllProcessesKilledNoLock()
	finalAliveCount := finalVerifyResult["alive_count"].(int)

	if finalAliveCount > 0 {
		logging.Errorf("最终验证: 仍有%d个进程无法杀死", finalAliveCount)
		errors = append(errors, fmt.Sprintf("最终验证失败: %d个进程无法杀死", finalAliveCount))
	}

	// 清理死亡进程的PID记录
	pm.pidManager.CleanupDeadPIDs()

	// 清理所有执行器
	pm.processes = make(map[string]*ProcessExecutor)

	if len(errors) > 0 {
		return fmt.Errorf("停止部分进程失败: %v", errors)
	}

	logging.Info("所有进程已停止并验证")
	return nil
}

// CleanupFinishedProcesses 清理已结束的进程
func (pm *ProcessManager) CleanupFinishedProcesses() {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	var toDelete []string

	for taskID, executor := range pm.processes {
		if !executor.IsRunning() {
			// 检查是否正在进行子进程监控
			if pm.pidManager.IsChildMonitoring(taskID) {
				logging.Debugf("进程已结束但正在进行子进程监控，暂不清理: %s", taskID)
				continue
			}
			toDelete = append(toDelete, taskID)
		}
	}

	for _, taskID := range toDelete {
		delete(pm.processes, taskID)
		logging.Debugf("清理已结束的进程: %s", taskID)
	}

	// 同时清理PID管理器中的死亡进程
	pm.pidManager.CleanupDeadPIDs()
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

// GetPIDStatus 获取PID状态信息
func (pm *ProcessManager) GetPIDStatus() map[string]interface{} {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	allPIDs := pm.pidManager.GetAllPIDs()
	result := make(map[string]interface{})

	result["total_pids"] = len(allPIDs)
	result["pids"] = make(map[string]interface{})

	for taskID, pid := range allPIDs {
		isRunning := pm.pidManager.IsProcessRunning(pid)
		result["pids"].(map[string]interface{})[taskID] = map[string]interface{}{
			"pid":        pid,
			"is_running": isRunning,
		}
	}

	return result
}

// ForceKillTask 强制杀死指定任务的所有进程（包括子进程）
func (pm *ProcessManager) ForceKillTask(taskID string) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	return pm.pidManager.ForceKillAllTaskProcesses(taskID)
}

// VerifyAllProcessesKilled 验证所有进程是否真的被杀死了
func (pm *ProcessManager) VerifyAllProcessesKilled() map[string]interface{} {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	allPIDs := pm.pidManager.GetAllPIDs()
	result := make(map[string]interface{})

	result["total_checked"] = len(allPIDs)
	result["alive_processes"] = make([]map[string]interface{}, 0)
	result["dead_processes"] = make([]string, 0)

	aliveCount := 0
	for taskID, pid := range allPIDs {
		isRunning := pm.pidManager.IsProcessRunning(pid)
		if isRunning {
			aliveCount++
			result["alive_processes"] = append(result["alive_processes"].([]map[string]interface{}), map[string]interface{}{
				"task_id": taskID,
				"pid":     pid,
			})
			logging.Warnf("发现存活进程: 任务=%s, PID=%d", taskID, pid)
		} else {
			result["dead_processes"] = append(result["dead_processes"].([]string), taskID)
			logging.Debugf("进程已死亡: 任务=%s, PID=%d", taskID, pid)
		}
	}

	result["alive_count"] = aliveCount
	result["dead_count"] = len(allPIDs) - aliveCount

	if aliveCount > 0 {
		logging.Warnf("验证结果: %d个进程仍然存活，%d个进程已死亡", aliveCount, len(allPIDs)-aliveCount)
	} else {
		logging.Infof("验证结果: 所有%d个进程都已被成功杀死", len(allPIDs))
	}

	return result
}

// ForceKillAllRemainingProcesses 强制杀死所有剩余进程
func (pm *ProcessManager) ForceKillAllRemainingProcesses() error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	// 先验证哪些进程还活着
	verifyResult := pm.VerifyAllProcessesKilled()
	aliveProcesses := verifyResult["alive_processes"].([]map[string]interface{})

	if len(aliveProcesses) == 0 {
		logging.Infof("没有发现存活的进程")
		return nil
	}

	logging.Warnf("发现%d个存活进程，开始强制杀死", len(aliveProcesses))

	var errors []string
	for _, processInfo := range aliveProcesses {
		taskID := processInfo["task_id"].(string)
		pid := processInfo["pid"].(int)

		logging.Warnf("强制杀死存活进程: 任务=%s, PID=%d", taskID, pid)
		if err := pm.pidManager.ForceKillPID(taskID, pid); err != nil {
			errors = append(errors, fmt.Sprintf("任务%s(PID:%d): %v", taskID, pid, err))
		}
	}

	// 再次验证
	time.Sleep(1 * time.Second)
	finalVerifyResult := pm.VerifyAllProcessesKilled()
	finalAliveCount := finalVerifyResult["alive_count"].(int)

	if finalAliveCount > 0 {
		logging.Errorf("强制杀死后仍有%d个进程存活", finalAliveCount)
		errors = append(errors, fmt.Sprintf("仍有%d个进程无法杀死", finalAliveCount))
	}

	if len(errors) > 0 {
		return fmt.Errorf("强制杀死进程失败: %v", errors)
	}

	logging.Infof("成功强制杀死所有剩余进程")
	return nil
}

// verifyAllProcessesKilledNoLock 验证所有进程是否真的被杀死了（无锁版本）
func (pm *ProcessManager) verifyAllProcessesKilledNoLock() map[string]interface{} {
	// 获取详细的进程统计信息
	stats := pm.pidManager.GetProcessStatistics()

	result := make(map[string]interface{})
	result["alive_processes"] = make([]map[string]interface{}, 0)
	result["dead_processes"] = make([]string, 0)

	// 从统计信息中提取数据
	totalProcessCount := stats["total_processes"].(int)
	aliveMain := stats["alive_main"].(int)
	aliveDirect := stats["alive_direct"].(int)
	aliveIndirect := stats["alive_indirect"].(int)
	deadMain := stats["dead_main"].(int)
	deadDirect := stats["dead_direct"].(int)
	deadIndirect := stats["dead_indirect"].(int)

	aliveCount := aliveMain + aliveDirect + aliveIndirect
	deadCount := deadMain + deadDirect + deadIndirect

	// 检查每个任务的存活进程
	allPIDs := pm.pidManager.GetAllPIDs()
	for taskID := range allPIDs {
		processes := pm.pidManager.GetAllProcesses(taskID)
		taskAliveCount := 0

		for _, proc := range processes {
			if pm.pidManager.IsProcessRunning(proc.PID) {
				taskAliveCount++

				// 判断进程类型
				processType := "间接子进程"
				if proc.IsMainProcess {
					processType = "主进程"
				} else if pm.pidManager.IsDirectChildProcess(proc, processes) {
					processType = "直接子进程"
				}

				result["alive_processes"] = append(result["alive_processes"].([]map[string]interface{}), map[string]interface{}{
					"task_id":      taskID,
					"pid":          proc.PID,
					"process_name": proc.ProcessName,
					"is_main":      proc.IsMainProcess,
					"process_type": processType,
				})
				logging.Warnf("发现存活进程: 任务=%s, PID=%d, 进程名=%s, 类型=%s",
					taskID, proc.PID, proc.ProcessName, processType)
			}
		}

		if taskAliveCount == 0 {
			result["dead_processes"] = append(result["dead_processes"].([]string), taskID)
			logging.Debugf("任务所有进程已死亡: 任务=%s", taskID)
		}
	}

	result["alive_count"] = aliveCount
	result["dead_count"] = deadCount
	result["total_process_count"] = totalProcessCount
	result["stats"] = stats

	// 优化的输出信息
	if aliveCount > 0 {
		logging.Warnf("验证结果: %d个进程仍然存活（主进程:%d, 直接子进程:%d, 间接子进程:%d），%d个进程已死亡（主进程:%d, 直接子进程:%d, 间接子进程:%d）",
			aliveCount, aliveMain, aliveDirect, aliveIndirect,
			deadCount, deadMain, deadDirect, deadIndirect)
	} else {
		if totalProcessCount > 0 {
			logging.Infof("验证结果: 所有%d个进程都已被成功杀死（主进程:%d, 直接子进程:%d, 间接子进程:%d）",
				totalProcessCount, deadMain, deadDirect, deadIndirect)
		} else {
			logging.Infof("验证结果: 没有需要验证的进程")
		}
	}

	return result
}

// forceKillAllRemainingProcessesNoLock 强制杀死所有剩余进程（无锁版本）
func (pm *ProcessManager) forceKillAllRemainingProcessesNoLock() error {
	// 先验证哪些进程还活着
	verifyResult := pm.verifyAllProcessesKilledNoLock()
	aliveProcesses := verifyResult["alive_processes"].([]map[string]interface{})

	if len(aliveProcesses) == 0 {
		logging.Infof("没有发现存活的进程")
		return nil
	}

	logging.Warnf("发现%d个存活进程，开始强制杀死", len(aliveProcesses))

	var errors []string
	for _, processInfo := range aliveProcesses {
		taskID := processInfo["task_id"].(string)
		pid := processInfo["pid"].(int)

		logging.Warnf("强制杀死存活进程: 任务=%s, PID=%d", taskID, pid)
		if err := pm.pidManager.ForceKillPID(taskID, pid); err != nil {
			errors = append(errors, fmt.Sprintf("任务%s(PID:%d): %v", taskID, pid, err))
		}
	}

	// 再次验证
	time.Sleep(1 * time.Second)
	finalVerifyResult := pm.verifyAllProcessesKilledNoLock()
	finalAliveCount := finalVerifyResult["alive_count"].(int)

	if finalAliveCount > 0 {
		logging.Errorf("强制杀死后仍有%d个进程存活", finalAliveCount)
		errors = append(errors, fmt.Sprintf("仍有%d个进程无法杀死", finalAliveCount))
	}

	if len(errors) > 0 {
		return fmt.Errorf("强制杀死进程失败: %v", errors)
	}

	logging.Infof("成功强制杀死所有剩余进程")
	return nil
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

// GetPIDManager 获取PID管理器
func (pm *ProcessManager) GetPIDManager() *PIDManager {
	return pm.pidManager
}
