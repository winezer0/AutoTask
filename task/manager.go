package task

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"autotask/config"
	"autotask/logging"
	"autotask/process"
	"autotask/scheduler"
)

// TaskManager 任务管理器
type TaskManager struct {
	mu             sync.RWMutex
	tasks          map[string]*Task
	scheduler      *scheduler.TaskScheduler
	processManager *process.ProcessManager
	ctx            context.Context
	cancel         context.CancelFunc
	wg             sync.WaitGroup
	running        bool
	logDir         string
}

// NewTaskManager 创建新的任务管理器
func NewTaskManager(logDir string) *TaskManager {
	ctx, cancel := context.WithCancel(context.Background())

	return &TaskManager{
		tasks:          make(map[string]*Task),
		scheduler:      scheduler.NewTaskScheduler(),
		processManager: process.NewProcessManager(logDir),
		ctx:            ctx,
		cancel:         cancel,
		logDir:         logDir,
	}
}

// LoadConfig 加载配置
func (tm *TaskManager) LoadConfig(cfg *config.Config) error {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	// 清理现有任务
	if err := tm.clearAllTasks(); err != nil {
		return fmt.Errorf("清理现有任务失败: %v", err)
	}

	// 创建新任务
	for i, taskConfig := range cfg.Tasks {
		taskID := fmt.Sprintf("task_%d_%s", i, taskConfig.TaskName)

		task := NewTask(taskID, &taskConfig)

		// 设置任务回调
		task.SetCallbacks(
			func() error { return tm.startTaskProcess(task) },
			func() error { return tm.stopTaskProcess(task) },
			func(err error) { tm.handleTaskError(task, err) },
		)

		tm.tasks[taskID] = task

		// 添加到调度器
		if err := tm.addTaskToScheduler(task); err != nil {
			return fmt.Errorf("添加任务到调度器失败: %v", err)
		}

		// 显示Cron描述
		if cronDesc, err := taskConfig.ValidateCron(); err == nil {
			logging.Infof("加载任务: %s (%s) - 调度: %s", taskConfig.TaskName, taskID, cronDesc)
		} else {
			logging.Infof("加载任务: %s (%s) - Cron解析错误: %v", taskConfig.TaskName, taskID, err)
		}

		// 如果有结束时间，也显示描述
		if taskConfig.HasEndTime() {
			if endDesc, err := taskConfig.ValidateEndCron(); err == nil && endDesc != "" {
				logging.Infof("  停止调度: %s", endDesc)
			}
		}
	}

	logging.Infof("成功加载 %d 个任务", len(cfg.Tasks))
	return nil
}

// addTaskToScheduler 添加任务到调度器
func (tm *TaskManager) addTaskToScheduler(task *Task) error {
	var runDuration time.Duration
	var err error

	if task.Config.HasRunTime() {
		runDuration, err = task.Config.GetRunDuration()
		if err != nil {
			return fmt.Errorf("解析运行时长失败: %v", err)
		}
	}

	return tm.scheduler.AddJob(
		task.ID,
		task.Config.TaskName,
		task.Config.StartTime,
		task.Config.EndTime,
		runDuration,
		func() error { return task.Start() },
		func() error {
			// 先强制停止所有相关进程（包括子进程），不管主进程是否存在
			if err := tm.forceStopAllTaskProcesses(task); err != nil {
				logging.Errorf("强制停止任务所有进程失败: %v", err)
			}
			// 再更新任务状态
			return task.Stop()
		},
	)
}

// startTaskProcess 启动任务进程
func (tm *TaskManager) startTaskProcess(task *Task) error {
	logging.Infof("启动任务进程: %s", task.Config.TaskName)

	// 使用配置中的启动器标记和子进程名
	if err := tm.processManager.StartProcessWithLauncherAndChildren(
		task.ID,
		task.Config.RunCmd,
		task.Config.LogNeed,
		task.Config.IsLauncherProcess(),
		task.Config.ChildProcesses,
	); err != nil {
		return fmt.Errorf("启动进程失败: %v", err)
	}

	// 获取进程信息
	if info, err := tm.processManager.GetProcessInfo(task.ID); err == nil {
		if pid, ok := info["pid"].(int); ok {
			task.SetPID(pid)
		}
	}

	// 简化版本：不再需要复杂的孤儿进程扫描
	logging.Debugf("任务进程启动完成: %s", task.Config.TaskName)

	return nil
}

// stopTaskProcess 停止任务进程
func (tm *TaskManager) stopTaskProcess(task *Task) error {
	logging.Infof("停止任务进程: %s", task.Config.TaskName)

	if err := tm.processManager.StopProcess(task.ID); err != nil {
		return fmt.Errorf("停止进程失败: %v", err)
	}

	task.SetPID(0)
	return nil
}

// handleTaskError 处理任务错误
func (tm *TaskManager) handleTaskError(task *Task, err error) {
	logging.Errorf("任务 %s 发生错误: %v", task.Config.TaskName, err)
}

// clearAllTasks 清理所有任务
func (tm *TaskManager) clearAllTasks() error {
	// 停止所有进程
	if err := tm.processManager.StopAllProcesses(); err != nil {
		logging.Errorf("停止所有进程失败: %v", err)
	}

	// 清理任务
	tm.tasks = make(map[string]*Task)

	return nil
}

// Start 启动任务管理器
func (tm *TaskManager) Start() error {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	if tm.running {
		return fmt.Errorf("任务管理器已经在运行")
	}

	// 启动调度器
	if err := tm.scheduler.Start(); err != nil {
		return fmt.Errorf("启动调度器失败: %v", err)
	}

	tm.running = true

	// 启动监控goroutine
	tm.wg.Add(1)
	go tm.monitor()

	logging.Info("任务管理器已启动")
	return nil
}

// Stop 停止任务管理器
func (tm *TaskManager) Stop() error {
	tm.mu.Lock()
	if !tm.running {
		tm.mu.Unlock()
		return nil
	}
	tm.running = false
	tm.mu.Unlock()

	// 停止调度器
	if err := tm.scheduler.Stop(); err != nil {
		logging.Errorf("停止调度器失败: %v", err)
	}

	// 停止所有进程
	if err := tm.processManager.StopAllProcesses(); err != nil {
		logging.Errorf("停止所有进程失败: %v", err)
	}

	// 取消上下文并等待goroutine结束
	tm.cancel()
	tm.wg.Wait()

	logging.Info("任务管理器已停止")
	return nil
}

// monitor 监控任务状态
func (tm *TaskManager) monitor() {
	defer tm.wg.Done()

	// 状态检查间隔：每5秒检查一次进程状态
	statusTicker := time.NewTicker(5 * time.Second)
	defer statusTicker.Stop()

	// 定期报告间隔：每30秒输出一次状态报告
	reportTicker := time.NewTicker(30 * time.Second)
	defer reportTicker.Stop()

	for {
		select {
		case <-tm.ctx.Done():
			return
		case <-statusTicker.C:
			tm.cleanupFinishedProcesses()
			tm.updateTaskStates()
		case <-reportTicker.C:
			tm.reportTaskStatus()
		}
	}
}

// reportTaskStatus 定期报告任务状态
func (tm *TaskManager) reportTaskStatus() {
	counts := tm.GetTaskCount()

	if counts["total"] == 0 {
		return
	}

	logging.Infof("Task Status Report - Total: %d, Running: %d, Idle: %d, Stopped: %d, Error: %d",
		counts["total"], counts["running"], counts["idle"], counts["stopped"], counts["error"])

	// 如果有运行中的任务，输出详细信息
	if counts["running"] > 0 {
		tm.mu.RLock()
		for _, task := range tm.tasks {
			if task.IsRunning() {
				duration := task.GetRunDuration()
				logging.Infof("Running Task: %s (PID: %d, Duration: %v)",
					task.Config.TaskName, task.GetPID(), duration)
			}
		}
		tm.mu.RUnlock()
	}

	// 如果有错误任务，输出错误信息
	if counts["error"] > 0 {
		tm.mu.RLock()
		for _, task := range tm.tasks {
			if task.HasError() && task.LastError != nil {
				logging.Errorf("Error Task: %s - %v", task.Config.TaskName, task.LastError)
			}
		}
		tm.mu.RUnlock()
	}
}

// cleanupFinishedProcesses 清理已结束的进程
func (tm *TaskManager) cleanupFinishedProcesses() {
	tm.processManager.CleanupFinishedProcesses()
}

// updateTaskStates 更新任务状态
func (tm *TaskManager) updateTaskStates() {
	tm.mu.RLock()
	tasks := make([]*Task, 0, len(tm.tasks))
	for _, task := range tm.tasks {
		tasks = append(tasks, task)
	}
	tm.mu.RUnlock()

	for _, task := range tasks {
		// 检查进程是否还在运行
		if task.IsRunning() && !tm.processManager.IsProcessRunning(task.ID) {
			// 进程已结束，更新任务状态
			task.State = TaskStateStopped
			task.LastStop = time.Now()
			task.SetPID(0)
			logging.Infof("任务 %s 的进程已结束", task.Config.TaskName)
		}
	}
}

// GetTaskInfo 获取任务信息
func (tm *TaskManager) GetTaskInfo(taskID string) (map[string]interface{}, error) {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	task, exists := tm.tasks[taskID]
	if !exists {
		return nil, fmt.Errorf("任务不存在: %s", taskID)
	}

	return task.GetInfo(), nil
}

// GetAllTasksInfo 获取所有任务信息
func (tm *TaskManager) GetAllTasksInfo() map[string]map[string]interface{} {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	result := make(map[string]map[string]interface{})

	for taskID, task := range tm.tasks {
		result[taskID] = task.GetInfo()
	}

	return result
}

// ManualStartTask 手动启动任务
func (tm *TaskManager) ManualStartTask(taskID string) error {
	tm.mu.RLock()
	task, exists := tm.tasks[taskID]
	tm.mu.RUnlock()

	if !exists {
		return fmt.Errorf("任务不存在: %s", taskID)
	}

	return task.Start()
}

// ManualStopTask 手动停止任务
func (tm *TaskManager) ManualStopTask(taskID string) error {
	tm.mu.RLock()
	task, exists := tm.tasks[taskID]
	tm.mu.RUnlock()

	if !exists {
		return fmt.Errorf("任务不存在: %s", taskID)
	}

	return task.Stop()
}

// GetTaskCount 获取任务数量统计
func (tm *TaskManager) GetTaskCount() map[string]int {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	counts := map[string]int{
		"total":   len(tm.tasks),
		"idle":    0,
		"running": 0,
		"stopped": 0,
		"error":   0,
	}

	for _, task := range tm.tasks {
		switch task.State {
		case TaskStateIdle:
			counts["idle"]++
		case TaskStateRunning:
			counts["running"]++
		case TaskStateStopped:
			counts["stopped"]++
		case TaskStateError:
			counts["error"]++
		}
	}

	return counts
}

// IsRunning 检查管理器是否在运行
func (tm *TaskManager) IsRunning() bool {
	tm.mu.RLock()
	defer tm.mu.RUnlock()
	return tm.running
}

// forceStopAllTaskProcesses 强制停止任务的所有进程（包括子进程），不管主进程是否存在
func (tm *TaskManager) forceStopAllTaskProcesses(task *Task) error {
	logging.Infof("强制停止任务所有进程: %s", task.Config.TaskName)

	// 方法1: 尝试通过进程管理器停止（如果主进程还存在）
	if err := tm.processManager.StopProcess(task.ID); err != nil {
		logging.Debugf("通过进程管理器停止失败（主进程可能已退出）: %v", err)
	}

	// 方法2: 直接通过PID管理器强制杀死所有相关进程
	if err := tm.processManager.GetPIDManager().ForceKillAllTaskProcesses(task.ID); err != nil {
		logging.Warnf("强制杀死任务进程失败: %v", err)
	}

	// 方法3: 查找并杀死所有可能的孤儿子进程
	if err := tm.killOrphanChildProcesses(task); err != nil {
		logging.Warnf("杀死孤儿子进程失败: %v", err)
	}

	return nil
}

// killOrphanChildProcesses 查找并杀死所有可能的孤儿子进程
func (tm *TaskManager) killOrphanChildProcesses(task *Task) error {
	logging.Debugf("查找并杀死孤儿子进程: %s", task.Config.TaskName)

	var allOrphanPIDs []int

	// 方法1: 获取记录的孤儿进程
	recordedOrphans := tm.processManager.GetPIDManager().GetOrphanProcesses(task.ID)
	if len(recordedOrphans) > 0 {
		logging.Infof("发现记录的孤儿进程: %v", recordedOrphans)
		allOrphanPIDs = append(allOrphanPIDs, recordedOrphans...)
	}

	// 方法2: 实时查找孤儿进程
	realtimeOrphans, err := tm.findOrphanProcessesByTask(task)
	if err != nil {
		logging.Warnf("实时查找孤儿进程失败: %v", err)
	} else if len(realtimeOrphans) > 0 {
		logging.Infof("发现实时孤儿进程: %v", realtimeOrphans)
		allOrphanPIDs = append(allOrphanPIDs, realtimeOrphans...)
	}

	// 去重
	allOrphanPIDs = tm.removeDuplicatePIDs(allOrphanPIDs)

	if len(allOrphanPIDs) == 0 {
		logging.Debugf("没有发现孤儿子进程")
		return nil
	}

	logging.Infof("总共发现%d个孤儿子进程: %v", len(allOrphanPIDs), allOrphanPIDs)

	// 杀死所有孤儿进程
	killedCount := 0
	for _, pid := range allOrphanPIDs {
		if err := tm.processManager.GetPIDManager().ForceKillPID(task.ID, pid); err != nil {
			logging.Warnf("杀死孤儿进程失败: PID=%d, 错误=%v", pid, err)
		} else {
			killedCount++
			logging.Infof("成功杀死孤儿进程: PID=%d", pid)
		}
	}

	// 清理孤儿进程记录
	tm.processManager.GetPIDManager().ClearOrphanProcesses(task.ID)

	logging.Infof("孤儿进程清理完成: 成功杀死=%d, 总计=%d", killedCount, len(allOrphanPIDs))
	return nil
}

// removeDuplicatePIDs 去除重复的PID
func (tm *TaskManager) removeDuplicatePIDs(pids []int) []int {
	seen := make(map[int]bool)
	result := []int{}

	for _, pid := range pids {
		if !seen[pid] {
			seen[pid] = true
			result = append(result, pid)
		}
	}

	return result
}

// findOrphanProcessesByTask 根据任务查找所有孤儿子进程
func (tm *TaskManager) findOrphanProcessesByTask(task *Task) ([]int, error) {
	var orphanPIDs []int

	// 检查任务配置中是否指定了子进程名列表
	if len(task.Config.ChildProcesses) == 0 {
		logging.Debugf("任务%s没有配置子进程名列表", task.Config.TaskName)
		return orphanPIDs, nil
	}

	logging.Debugf("查找孤儿进程: 任务=%s, 配置的子进程名=%v", task.Config.TaskName, task.Config.ChildProcesses)

	// 查找所有匹配的进程
	for _, childProcessName := range task.Config.ChildProcesses {
		pids, err := tm.findProcessesByName(childProcessName)
		if err != nil {
			logging.Warnf("查找进程%s失败: %v", childProcessName, err)
			continue
		}
		if len(pids) > 0 {
			logging.Infof("发现%d个%s进程: %v", len(pids), childProcessName, pids)
			orphanPIDs = append(orphanPIDs, pids...)
		}
	}

	return orphanPIDs, nil
}

// findProcessesByName 通过进程名查找进程
func (tm *TaskManager) findProcessesByName(processPattern string) ([]int, error) {
	var pids []int

	// 使用tasklist命令查找匹配的进程
	cmd := exec.Command("tasklist", "/FO", "CSV", "/NH")
	output, err := cmd.Output()
	if err != nil {
		return pids, fmt.Errorf("执行tasklist命令失败: %v", err)
	}

	lines := strings.Split(string(output), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		// 解析CSV格式的输出: "ProcessName.exe","PID","Console","1","Memory"
		fields := strings.Split(line, ",")
		if len(fields) >= 2 {
			processName := strings.Trim(fields[0], "\"")
			lowerProcessName := strings.ToLower(processName)

			// 检查是否匹配模式
			if strings.Contains(lowerProcessName, strings.ToLower(processPattern)) {
				pidStr := strings.Trim(fields[1], "\"")
				if pid, err := strconv.Atoi(pidStr); err == nil {
					pids = append(pids, pid)
				}
			}
		}
	}

	return pids, nil
}

// scanAndRecordOrphanProcesses 扫描并记录孤儿进程
func (tm *TaskManager) scanAndRecordOrphanProcesses(task *Task) {
	if len(task.Config.ChildProcesses) == 0 {
		return
	}

	logging.Debugf("扫描孤儿进程: 任务=%s, 子进程名=%v", task.Config.TaskName, task.Config.ChildProcesses)

	// 启动后台goroutine持续扫描孤儿进程
	go func() {
		ticker := time.NewTicker(2 * time.Second) // 每2秒扫描一次
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				// 检查任务是否还在运行
				if !tm.isTaskRunning(task.ID) {
					logging.Debugf("任务%s已停止，停止孤儿进程扫描", task.Config.TaskName)
					return
				}

				// 扫描孤儿进程
				for _, childProcessName := range task.Config.ChildProcesses {
					pids, err := tm.findProcessesByName(childProcessName)
					if err != nil {
						continue
					}

					// 将找到的进程添加到孤儿进程列表
					for _, pid := range pids {
						tm.processManager.GetPIDManager().AddOrphanProcess(task.ID, pid)
					}
				}
			}
		}
	}()
}

// isTaskRunning 检查任务是否正在运行
func (tm *TaskManager) isTaskRunning(taskID string) bool {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	if task, exists := tm.tasks[taskID]; exists {
		return task.IsRunning()
	}

	return false
}
