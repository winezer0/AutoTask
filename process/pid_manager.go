package process

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"autotask/logging"
)

// ProcessInfo 进程信息
type ProcessInfo struct {
	PID           int       `json:"pid"`
	ParentPID     int       `json:"parent_pid"`
	ProcessName   string    `json:"process_name"`
	CommandLine   string    `json:"command_line"`
	StartTime     time.Time `json:"start_time"`
	IsMainProcess bool      `json:"is_main_process"`
	IsLauncher    bool      `json:"is_launcher"` // 是否为启动器进程
}

// PIDManager 进程ID管理器
type PIDManager struct {
	mu              sync.RWMutex
	processes       map[string][]*ProcessInfo // taskID -> ProcessInfo列表（支持多个进程）
	childMonitoring map[string]bool           // taskID -> 是否正在进行子进程监控
	orphanProcesses map[string][]int          // taskID -> 孤儿进程PID列表
	finder          *ProcessFinder            // 进程查找器
	killer          *ProcessKiller            // 进程杀死器
}

// NewPIDManager 创建新的PID管理器
func NewPIDManager() *PIDManager {
	return &PIDManager{
		processes:       make(map[string][]*ProcessInfo),
		childMonitoring: make(map[string]bool),
		orphanProcesses: make(map[string][]int),
		finder:          NewProcessFinder(),
		killer:          NewProcessKiller(),
	}
}

// AddOrphanProcess 添加孤儿进程PID
func (pm *PIDManager) AddOrphanProcess(taskID string, pid int) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	if pm.orphanProcesses[taskID] == nil {
		pm.orphanProcesses[taskID] = make([]int, 0)
	}

	// 检查是否已存在
	for _, existingPID := range pm.orphanProcesses[taskID] {
		if existingPID == pid {
			return // 已存在，不重复添加
		}
	}

	pm.orphanProcesses[taskID] = append(pm.orphanProcesses[taskID], pid)
	logging.Debugf("添加孤儿进程: 任务=%s, PID=%d", taskID, pid)
}

// GetOrphanProcesses 获取任务的孤儿进程列表
func (pm *PIDManager) GetOrphanProcesses(taskID string) []int {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	if pids, exists := pm.orphanProcesses[taskID]; exists {
		// 返回副本，避免并发修改
		result := make([]int, len(pids))
		copy(result, pids)
		return result
	}

	return []int{}
}

// ClearOrphanProcesses 清理任务的孤儿进程记录
func (pm *PIDManager) ClearOrphanProcesses(taskID string) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	delete(pm.orphanProcesses, taskID)
	logging.Debugf("清理孤儿进程记录: 任务=%s", taskID)
}

// GetProcessStatistics 获取进程统计信息（区分主进程、直接子进程、间接子进程）
func (pm *PIDManager) GetProcessStatistics() map[string]interface{} {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	stats := map[string]interface{}{
		"main_processes":    0,
		"direct_children":   0,
		"indirect_children": 0,
		"total_processes":   0,
		"alive_main":        0,
		"alive_direct":      0,
		"alive_indirect":    0,
		"dead_main":         0,
		"dead_direct":       0,
		"dead_indirect":     0,
		"tasks":             make(map[string]map[string]interface{}),
	}

	tasks := stats["tasks"].(map[string]map[string]interface{})

	for taskID, processes := range pm.processes {
		taskStats := map[string]interface{}{
			"main_processes":    0,
			"direct_children":   0,
			"indirect_children": 0,
			"alive_main":        0,
			"alive_direct":      0,
			"alive_indirect":    0,
			"dead_main":         0,
			"dead_direct":       0,
			"dead_indirect":     0,
		}

		for _, proc := range processes {
			isAlive := pm.IsProcessRunning(proc.PID)

			if proc.IsMainProcess {
				stats["main_processes"] = stats["main_processes"].(int) + 1
				taskStats["main_processes"] = taskStats["main_processes"].(int) + 1
				if isAlive {
					stats["alive_main"] = stats["alive_main"].(int) + 1
					taskStats["alive_main"] = taskStats["alive_main"].(int) + 1
				} else {
					stats["dead_main"] = stats["dead_main"].(int) + 1
					taskStats["dead_main"] = taskStats["dead_main"].(int) + 1
				}
			} else {
				// 判断是直接子进程还是间接子进程
				isDirect := pm.IsDirectChildProcess(proc, processes)

				if isDirect {
					stats["direct_children"] = stats["direct_children"].(int) + 1
					taskStats["direct_children"] = taskStats["direct_children"].(int) + 1
					if isAlive {
						stats["alive_direct"] = stats["alive_direct"].(int) + 1
						taskStats["alive_direct"] = taskStats["alive_direct"].(int) + 1
					} else {
						stats["dead_direct"] = stats["dead_direct"].(int) + 1
						taskStats["dead_direct"] = taskStats["dead_direct"].(int) + 1
					}
				} else {
					stats["indirect_children"] = stats["indirect_children"].(int) + 1
					taskStats["indirect_children"] = taskStats["indirect_children"].(int) + 1
					if isAlive {
						stats["alive_indirect"] = stats["alive_indirect"].(int) + 1
						taskStats["alive_indirect"] = taskStats["alive_indirect"].(int) + 1
					} else {
						stats["dead_indirect"] = stats["dead_indirect"].(int) + 1
						taskStats["dead_indirect"] = taskStats["dead_indirect"].(int) + 1
					}
				}
			}
		}

		tasks[taskID] = taskStats
	}

	stats["total_processes"] = stats["main_processes"].(int) + stats["direct_children"].(int) + stats["indirect_children"].(int)

	return stats
}

// RecordPID 记录主进程PID
func (pm *PIDManager) RecordPID(taskID string, pid int) {
	pm.RecordPIDWithConfig(taskID, pid, false) // 默认不是启动器
}

// RecordPIDWithConfig 记录主进程PID（带配置信息）
func (pm *PIDManager) RecordPIDWithConfig(taskID string, pid int, isLauncherFromConfig bool) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	processName := pm.finder.GetProcessName(pid)

	// 完全依赖配置中的启动器标记，不进行自动识别
	isLauncher := isLauncherFromConfig

	processInfo := &ProcessInfo{
		PID:           pid,
		ProcessName:   processName,
		CommandLine:   pm.finder.GetProcessCommandLine(pid),
		StartTime:     time.Now(),
		IsMainProcess: true,
		IsLauncher:    isLauncher,
	}

	pm.processes[taskID] = []*ProcessInfo{processInfo}
	pm.childMonitoring[taskID] = true // 标记正在进行子进程监控

	if isLauncher {
		logging.Infof("记录启动器进程: 任务=%s, PID=%d, 进程名=%s (用户配置)", taskID, pid, processInfo.ProcessName)
	} else {
		logging.Infof("记录普通进程: 任务=%s, PID=%d, 进程名=%s", taskID, pid, processInfo.ProcessName)
	}

	// 启动子进程监控，传递进程名
	go pm.monitorChildProcesses(taskID, pid, processName)
}

// RemovePID 强制移除任务的所有PID记录
func (pm *PIDManager) RemovePID(taskID string) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if processes, exists := pm.processes[taskID]; exists {
		for _, proc := range processes {
			logging.Debugf("移除进程记录: 任务=%s, PID=%d, 进程名=%s", taskID, proc.PID, proc.ProcessName)
		}
		delete(pm.processes, taskID)
		delete(pm.childMonitoring, taskID) // 清理子进程监控标记
		logging.Debugf("已清理任务记录: 任务=%s", taskID)
	}
}

// GetPID 获取任务的主进程PID
func (pm *PIDManager) GetPID(taskID string) (int, bool) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	if processes, exists := pm.processes[taskID]; exists && len(processes) > 0 {
		// 返回主进程PID
		for _, proc := range processes {
			if proc.IsMainProcess {
				return proc.PID, true
			}
		}
		// 如果没有主进程，返回第一个
		return processes[0].PID, true
	}
	return 0, false
}

// GetAllProcesses 获取任务的所有进程
func (pm *PIDManager) GetAllProcesses(taskID string) []*ProcessInfo {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	if processes, exists := pm.processes[taskID]; exists {
		// 返回副本
		result := make([]*ProcessInfo, len(processes))
		copy(result, processes)
		return result
	}
	return nil
}

// getProcessName 获取进程名称（修复版本）

// monitorChildProcesses 监控子进程（简化版本，只通过进程关系查找）
func (pm *PIDManager) monitorChildProcesses(taskID string, parentPID int, parentProcessName string) {
	logging.Debugf("开始监控子进程: 任务=%s, 父进程PID=%d", taskID, parentPID)
	logging.Infof("父进程信息: PID=%d, 进程名=%s", parentPID, parentProcessName)

	// 等待一小段时间让子进程启动
	time.Sleep(1000 * time.Millisecond)

	// 简化的监控循环，只监控10轮（5秒）
	monitoringRounds := 10
	logging.Debugf("使用简化监控配置: 父进程=%s, 监控轮次=%d", parentProcessName, monitoringRounds)

	for i := 0; i < monitoringRounds; i++ {
		// 只通过进程关系查找直接子进程和孙子进程
		directChildren := pm.finder.FindChildProcesses(parentPID)

		// 查找孙子进程（只查找一层）
		var grandChildren []int
		for _, childPID := range directChildren {
			grandChildPIDs := pm.finder.FindChildProcesses(childPID)
			grandChildren = append(grandChildren, grandChildPIDs...)
		}

		// 合并所有子进程
		allChildren := append(directChildren, grandChildren...)
		allChildren = pm.finder.RemoveDuplicatePIDs(allChildren)

		logging.Debugf("监控轮次%d: 父进程名=%s, 直接子进程=%v, 孙子进程=%v, 总子进程=%v",
			i+1, parentProcessName, directChildren, grandChildren, allChildren)

		if len(allChildren) > 0 {
			pm.mu.Lock()
			if processes, exists := pm.processes[taskID]; exists {
				// 添加新发现的子进程
				for _, childPID := range allChildren {
					found := false
					for _, proc := range processes {
						if proc.PID == childPID {
							found = true
							break
						}
					}
					if !found {
						childInfo := &ProcessInfo{
							PID:           childPID,
							ParentPID:     parentPID,
							ProcessName:   pm.finder.GetProcessName(childPID),
							CommandLine:   pm.finder.GetProcessCommandLine(childPID),
							StartTime:     time.Now(),
							IsMainProcess: false,
						}
						pm.processes[taskID] = append(pm.processes[taskID], childInfo)
						logging.Infof("发现子进程: 任务=%s, 子进程PID=%d, 进程名=%s, 父进程PID=%d",
							taskID, childPID, childInfo.ProcessName, parentPID)
					}
				}
			}
			pm.mu.Unlock()
		}

		time.Sleep(500 * time.Millisecond)
	}

	// 最终报告和清理
	pm.mu.Lock()
	if processes, exists := pm.processes[taskID]; exists {
		totalProcesses := len(processes)
		childProcesses := 0
		for _, proc := range processes {
			if !proc.IsMainProcess {
				childProcesses++
			}
		}
		logging.Infof("子进程监控结束: 任务=%s, 父进程PID=%d, 父进程名=%s, 总进程数=%d, 子进程数=%d",
			taskID, parentPID, parentProcessName, totalProcesses, childProcesses)

		// 标记子进程监控结束
		pm.childMonitoring[taskID] = false

		// 如果没有发现子进程，清理任务记录
		if childProcesses == 0 {
			logging.Debugf("没有发现子进程，清理任务记录: 任务=%s", taskID)
			delete(pm.processes, taskID)
			delete(pm.childMonitoring, taskID)
		} else {
			logging.Debugf("发现%d个子进程，保留任务记录: 任务=%s", childProcesses, taskID)
		}
	}
	pm.mu.Unlock()
}

// getSystemProcessSnapshot 获取系统进程快照
func (pm *PIDManager) getSystemProcessSnapshot() map[int]string {
	snapshot := make(map[int]string)

	if runtime.GOOS == "windows" {
		cmd := exec.Command("tasklist", "/FO", "CSV", "/NH")
		if output, err := cmd.Output(); err == nil {
			lines := strings.Split(string(output), "\n")
			for _, line := range lines {
				if strings.Contains(line, ",") {
					parts := strings.Split(line, ",")
					if len(parts) >= 2 {
						processName := strings.Trim(parts[0], "\"")
						pidStr := strings.Trim(parts[1], "\"")
						if pid, err := strconv.Atoi(pidStr); err == nil {
							snapshot[pid] = processName
						}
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

// findAllDescendantProcesses 递归查找所有后代进程（包括孤儿进程）
func (pm *PIDManager) findAllDescendantProcesses(originalParentPID int, processName string, initialSnapshot map[int]string) []int {
	var allDescendants []int

	// 方法1: 查找直接子进程
	directChildren := pm.finder.FindChildProcesses(originalParentPID)
	allDescendants = append(allDescendants, directChildren...)

	// 方法2: 递归查找子进程的子进程
	for _, childPID := range directChildren {
		grandChildren := pm.findAllDescendantProcesses(childPID, processName, initialSnapshot)
		allDescendants = append(allDescendants, grandChildren...)
	}

	// 移除方法3: 不再使用进程快照对比查找孤儿进程

	// 方法4: 使用进程启动时间查找可能相关的进程
	timeBasedProcesses := pm.findProcessesByStartTime(originalParentPID, initialSnapshot)
	allDescendants = append(allDescendants, timeBasedProcesses...)

	// 去重
	return pm.removeDuplicatePIDs(allDescendants)
}

// findOrphanProcessesByPattern 通过模式匹配查找孤儿进程
func (pm *PIDManager) findOrphanProcessesByPattern(initialSnapshot map[int]string, patterns []string) []int {
	var orphanPIDs []int
	currentSnapshot := pm.getSystemProcessSnapshot()

	for pid, processName := range currentSnapshot {
		// 检查是否是新出现的进程
		if _, existed := initialSnapshot[pid]; !existed {
			// 检查进程名是否匹配模式
			lowerProcessName := strings.ToLower(processName)
			for _, pattern := range patterns {
				if strings.Contains(lowerProcessName, pattern) {
					orphanPIDs = append(orphanPIDs, pid)
					logging.Infof("发现可能的孤儿进程: PID=%d, 进程名=%s", pid, processName)
					break
				}
			}
		}
	}

	return orphanPIDs
}

// findProcessesByStartTime 通过启动时间查找相关进程
func (pm *PIDManager) findProcessesByStartTime(parentPID int, initialSnapshot map[int]string) []int {
	var relatedPIDs []int

	// 获取父进程的启动时间（如果还存在）
	parentStartTime := pm.getProcessStartTime(parentPID)
	if parentStartTime.IsZero() {
		return relatedPIDs
	}

	currentSnapshot := pm.getSystemProcessSnapshot()

	// 查找在父进程启动后短时间内启动的新进程
	for pid, processName := range currentSnapshot {
		if _, existed := initialSnapshot[pid]; !existed {
			processStartTime := pm.getProcessStartTime(pid)
			if !processStartTime.IsZero() {
				timeDiff := processStartTime.Sub(parentStartTime)
				// 如果进程在父进程启动后5秒内启动，认为可能相关
				if timeDiff >= 0 && timeDiff <= 5*time.Second {
					relatedPIDs = append(relatedPIDs, pid)
					logging.Debugf("发现时间相关进程: PID=%d, 进程名=%s, 时间差=%v", pid, processName, timeDiff)
				}
			}
		}
	}

	return relatedPIDs
}

// getProcessStartTime 获取进程启动时间
func (pm *PIDManager) getProcessStartTime(pid int) time.Time {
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
			dateStr := strings.TrimSpace(string(output))
			// 尝试解析不同的时间格式
			formats := []string{
				"Mon Jan 2 15:04:05 2006",
				"Jan 2 15:04:05 2006",
				"2006-01-02 15:04:05",
			}
			for _, format := range formats {
				if t, err := time.Parse(format, dateStr); err == nil {
					return t
				}
			}
		}
	}

	return time.Time{}
}

// recursiveKillChildren 递归杀死进程的所有子进程
func (pm *PIDManager) recursiveKillChildren(parentPID int) int {
	killedCount := 0

	// 查找直接子进程
	childPIDs := pm.finder.FindChildProcesses(parentPID)

	for _, childPID := range childPIDs {
		if pm.IsProcessRunning(childPID) {
			// 递归杀死子进程的子进程
			grandChildrenKilled := pm.recursiveKillChildren(childPID)
			killedCount += grandChildrenKilled

			// 杀死子进程本身
			processName := pm.finder.GetProcessName(childPID)
			logging.Infof("递归杀死子进程: PID=%d, 进程名=%s", childPID, processName)

			if err := pm.ForceKillPID("recursive", childPID); err != nil {
				logging.Warnf("递归杀死子进程失败: PID=%d, 错误=%v", childPID, err)
			} else {
				killedCount++
			}
		}
	}

	return killedCount
}

// IsChildMonitoring 检查任务是否正在进行子进程监控
func (pm *PIDManager) IsChildMonitoring(taskID string) bool {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	isMonitoring, exists := pm.childMonitoring[taskID]
	return exists && isMonitoring
}

// IsDirectChildProcess 判断是否为直接子进程（简化版本）
func (pm *PIDManager) IsDirectChildProcess(proc *ProcessInfo, allProcesses []*ProcessInfo) bool {
	// 查找主进程
	var mainProcess *ProcessInfo
	for _, p := range allProcesses {
		if p.IsMainProcess {
			mainProcess = p
			break
		}
	}

	if mainProcess == nil {
		return false
	}

	// 简化判断：如果父进程PID是主进程PID，则认为是直接子进程
	return proc.ParentPID == mainProcess.PID
}

// removeDuplicatePIDs 去除重复的PID
func (pm *PIDManager) removeDuplicatePIDs(pids []int) []int {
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

// IsProcessRunning 检查进程是否还在运行
func (pm *PIDManager) IsProcessRunning(pid int) bool {
	return pm.killer.IsProcessRunning(pid)
}

// ForceKillPID 强制杀死指定PID的进程
func (pm *PIDManager) ForceKillPID(taskID string, pid int) error {
	logging.Warnf("强制杀死进程: 任务=%s, PID=%d", taskID, pid)

	// 先检查进程是否还在运行
	if !pm.killer.IsProcessRunning(pid) {
		logging.Infof("进程已经不存在: PID=%d", pid)
		pm.RemovePID(taskID)
		return nil
	}

	// 查找进程信息，判断是否为启动器进程
	isLauncher := pm.isProcessLauncherInRecords(taskID, pid)

	if isLauncher {
		// 对于启动器进程，使用无验证的杀死方法
		logging.Debugf("使用启动器进程杀死方法: PID=%d", pid)
		if err := pm.killer.ForceKillPIDWithoutVerification(pid); err != nil {
			return err
		}
	} else {
		// 对于长期运行进程，使用标准的杀死方法
		logging.Debugf("使用标准进程杀死方法: PID=%d", pid)
		if err := pm.killer.ForceKillPID(pid); err != nil {
			return err
		}
	}

	// 移除PID记录
	pm.RemovePID(taskID)
	return nil
}

// isProcessLauncherInRecords 检查记录中的进程是否为启动器
func (pm *PIDManager) isProcessLauncherInRecords(taskID string, pid int) bool {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	if processes, exists := pm.processes[taskID]; exists {
		for _, proc := range processes {
			if proc.PID == pid {
				return proc.IsLauncher
			}
		}
	}

	// 如果在记录中找不到，默认不是启动器进程
	return false
}

// forceKillUnix Unix/Linux平台强制杀死进程
func (pm *PIDManager) forceKillUnix(pid int) error {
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

// CleanupDeadPIDs 清理已死亡的进程PID记录
func (pm *PIDManager) CleanupDeadPIDs() {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	var toDelete []string
	cleanedCount := 0

	for taskID, processes := range pm.processes {
		var aliveProcesses []*ProcessInfo
		for _, proc := range processes {
			if pm.IsProcessRunning(proc.PID) {
				aliveProcesses = append(aliveProcesses, proc)
			} else {
				logging.Debugf("发现死亡进程: 任务=%s, PID=%d, 进程名=%s", taskID, proc.PID, proc.ProcessName)
				cleanedCount++
			}
		}

		if len(aliveProcesses) == 0 {
			// 检查是否正在进行子进程监控
			if isMonitoring, exists := pm.childMonitoring[taskID]; exists && isMonitoring {
				logging.Debugf("任务正在进行子进程监控，暂不清理: 任务=%s", taskID)
				// 保留任务记录，但清空进程列表
				pm.processes[taskID] = []*ProcessInfo{}
			} else {
				toDelete = append(toDelete, taskID)
			}
		} else {
			pm.processes[taskID] = aliveProcesses
		}
	}

	for _, taskID := range toDelete {
		delete(pm.processes, taskID)
	}

	if cleanedCount > 0 {
		logging.Infof("清理了%d个死亡进程的PID记录", cleanedCount)
	}
}

// GetAllPIDs 获取所有PID记录（返回主进程PID）
func (pm *PIDManager) GetAllPIDs() map[string]int {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	result := make(map[string]int)
	for taskID, processes := range pm.processes {
		if len(processes) > 0 {
			// 优先返回主进程PID
			for _, proc := range processes {
				if proc.IsMainProcess {
					result[taskID] = proc.PID
					break
				}
			}
			// 如果没有主进程，返回第一个
			if _, exists := result[taskID]; !exists {
				result[taskID] = processes[0].PID
			}
		}
	}
	return result
}

// ForceKillAllPIDs 强制杀死所有记录的进程
func (pm *PIDManager) ForceKillAllPIDs() error {
	pm.mu.RLock()
	allProcesses := make(map[string][]*ProcessInfo)
	for taskID, processes := range pm.processes {
		// 复制进程列表
		processCopy := make([]*ProcessInfo, len(processes))
		copy(processCopy, processes)
		allProcesses[taskID] = processCopy
	}
	pm.mu.RUnlock()

	var errors []string
	for taskID, processes := range allProcesses {
		for _, proc := range processes {
			if err := pm.ForceKillPID(taskID, proc.PID); err != nil {
				errors = append(errors, fmt.Sprintf("任务%s(PID:%d,%s): %v", taskID, proc.PID, proc.ProcessName, err))
			}
		}
	}

	if len(errors) > 0 {
		return fmt.Errorf("部分进程杀死失败: %v", errors)
	}

	return nil
}

// ForceKillAllTaskProcesses 强制杀死任务的所有进程（包括子进程）
func (pm *PIDManager) ForceKillAllTaskProcesses(taskID string) error {
	// 等待子进程监控完成，确保所有子进程都被发现
	logging.Debugf("等待子进程监控完成: 任务=%s", taskID)
	time.Sleep(3 * time.Second)

	pm.mu.RLock()
	processes := pm.processes[taskID]
	if len(processes) == 0 {
		pm.mu.RUnlock()
		logging.Debugf("任务 %s 没有记录的进程，跳过强制杀死", taskID)
		return nil // 没有进程不是错误，直接返回成功
	}

	// 复制进程列表
	processCopy := make([]*ProcessInfo, len(processes))
	copy(processCopy, processes)
	pm.mu.RUnlock()

	logging.Infof("开始强制杀死任务的所有进程: 任务=%s, 进程数=%d", taskID, len(processCopy))

	var errors []string
	killedCount := 0

	// 按照子进程优先的顺序杀死（避免父进程先死导致子进程变成孤儿进程）
	for _, proc := range processCopy {
		if !proc.IsMainProcess { // 先杀子进程
			if pm.IsProcessRunning(proc.PID) {
				logging.Infof("强制杀死子进程: PID=%d, 进程名=%s", proc.PID, proc.ProcessName)

				// 递归杀死该进程的所有子进程
				childrenKilled := pm.recursiveKillChildren(proc.PID)
				killedCount += childrenKilled

				// 杀死该进程本身
				if err := pm.ForceKillPID(taskID, proc.PID); err != nil {
					errors = append(errors, fmt.Sprintf("子进程PID:%d(%s): %v", proc.PID, proc.ProcessName, err))
				} else {
					killedCount++
				}
			}
		}
	}

	// 再杀主进程
	for _, proc := range processCopy {
		if proc.IsMainProcess {
			if pm.IsProcessRunning(proc.PID) {
				logging.Infof("强制杀死主进程: PID=%d, 进程名=%s", proc.PID, proc.ProcessName)
				if err := pm.ForceKillPID(taskID, proc.PID); err != nil {
					errors = append(errors, fmt.Sprintf("主进程PID:%d(%s): %v", proc.PID, proc.ProcessName, err))
				} else {
					killedCount++
				}
			}
		}
	}

	logging.Infof("任务进程杀死完成: 任务=%s, 成功杀死=%d, 错误=%d", taskID, killedCount, len(errors))

	if len(errors) > 0 {
		return fmt.Errorf("部分进程杀死失败: %v", errors)
	}

	return nil
}

// forceKillWindowsAggressive Windows平台更强力的进程终止方法
func (pm *PIDManager) forceKillWindowsAggressive(pid int) error {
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

	logging.Debugf("所有强力方法都失败了: PID=%d", pid)
	return fmt.Errorf("强力终止方法失败: PID=%d", pid)
}

// forceKillUnixAggressive Unix/Linux平台更强力的进程终止方法
func (pm *PIDManager) forceKillUnixAggressive(pid int) error {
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

	logging.Debugf("所有强力方法都失败了: PID=%d", pid)
	return fmt.Errorf("强力终止方法失败: PID=%d", pid)
}

// logProcessInfo 记录进程信息用于调试
func (pm *PIDManager) logProcessInfo(pid int) {
	logging.Debugf("记录进程信息用于调试: PID=%d", pid)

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

// MarkMainProcessExited 标记主进程已退出（但保留任务记录以便子进程监控）
func (pm *PIDManager) MarkMainProcessExited(taskID string) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if processes, exists := pm.processes[taskID]; exists {
		for _, proc := range processes {
			if proc.IsMainProcess {
				logging.Debugf("标记主进程已退出: 任务=%s, PID=%d, 进程名=%s", taskID, proc.PID, proc.ProcessName)
				// 可以在这里添加一个标记，但为了简单起见，我们暂时保留记录
				break
			}
		}
		logging.Debugf("保留任务记录以便子进程监控: 任务=%s", taskID)
	}
}
