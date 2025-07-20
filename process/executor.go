package process

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"autotask/logging"
)

// ProcessExecutor 进程执行器
type ProcessExecutor struct {
	cmd               *exec.Cmd
	ctx               context.Context
	cancel            context.CancelFunc
	mu                sync.RWMutex
	running           bool
	startTime         time.Time
	logOutput         bool
	logFile           *os.File
	outputPipe        io.ReadCloser
	errorPipe         io.ReadCloser
	wg                sync.WaitGroup
	taskID            string                // 任务ID
	pidManager        *PIDManager           // PID管理器（保留兼容性）
	simpleManager     *SimpleProcessManager // 简化的进程管理器
	isLauncher        bool                  // 是否为启动器进程
	childProcessNames []string              // 子进程名列表
}

// NewProcessExecutor 创建新的进程执行器
func NewProcessExecutor(command string, logOutput bool, logDir string, taskID string, pidManager *PIDManager) (*ProcessExecutor, error) {
	return NewProcessExecutorWithLauncher(command, logOutput, logDir, taskID, pidManager, false)
}

// NewProcessExecutorWithLauncher 创建新的进程执行器（带启动器标记）
func NewProcessExecutorWithLauncher(command string, logOutput bool, logDir string, taskID string, pidManager *PIDManager, isLauncher bool) (*ProcessExecutor, error) {
	return NewProcessExecutorWithLauncherAndChildren(command, logOutput, logDir, taskID, pidManager, isLauncher, nil)
}

// NewEmptyProcessExecutor 创建空的进程执行器（用于定时清理子进程）
func NewEmptyProcessExecutor(taskID string, pidManager *PIDManager, childProcessNames []string) *ProcessExecutor {
	ctx, cancel := context.WithCancel(context.Background())

	return &ProcessExecutor{
		ctx:               ctx,
		cancel:            cancel,
		logOutput:         false,
		taskID:            taskID,
		pidManager:        pidManager,
		simpleManager:     NewSimpleProcessManager(),
		isLauncher:        true, // 空命令任务总是作为启动器处理
		childProcessNames: childProcessNames,
		running:           false, // 空命令任务不运行实际进程
		startTime:         time.Now(),
	}
}

// NewProcessExecutorWithLauncherAndChildren 创建新的进程执行器（带启动器标记和子进程名）
func NewProcessExecutorWithLauncherAndChildren(command string, logOutput bool, logDir string, taskID string, pidManager *PIDManager, isLauncher bool, childProcessNames []string) (*ProcessExecutor, error) {
	ctx, cancel := context.WithCancel(context.Background())

	executor := &ProcessExecutor{
		ctx:               ctx,
		cancel:            cancel,
		logOutput:         logOutput,
		taskID:            taskID,
		pidManager:        pidManager,
		simpleManager:     NewSimpleProcessManager(),
		isLauncher:        isLauncher,
		childProcessNames: childProcessNames,
	}

	// 解析命令
	if err := executor.parseCommand(command); err != nil {
		cancel()
		return nil, fmt.Errorf("解析命令失败: %v", err)
	}

	// 如果需要记录日志，创建日志文件
	if logOutput && logDir != "" {
		if err := executor.setupLogFile(logDir, command); err != nil {
			cancel()
			return nil, fmt.Errorf("设置日志文件失败: %v", err)
		}
	}

	return executor, nil
}

// parseCommand 解析命令字符串
func (pe *ProcessExecutor) parseCommand(command string) error {
	command = strings.TrimSpace(command)
	if command == "" {
		return fmt.Errorf("命令不能为空")
	}

	var cmd *exec.Cmd

	// 根据操作系统选择不同的命令执行方式
	if runtime.GOOS == "windows" {
		// Windows系统
		if strings.Contains(command, " ") {
			// 包含参数的命令
			parts := strings.Fields(command)
			if len(parts) > 1 {
				cmd = exec.CommandContext(pe.ctx, parts[0], parts[1:]...)
			} else {
				cmd = exec.CommandContext(pe.ctx, parts[0])
			}
		} else {
			// 单个命令或可执行文件
			cmd = exec.CommandContext(pe.ctx, command)
		}
	} else {
		// Linux/Unix系统
		if strings.Contains(command, " ") {
			// 使用shell执行复杂命令
			cmd = exec.CommandContext(pe.ctx, "/bin/sh", "-c", command)
		} else {
			// 直接执行单个命令
			cmd = exec.CommandContext(pe.ctx, command)
		}
	}

	pe.cmd = cmd
	return nil
}

// setupLogFile 设置日志文件
func (pe *ProcessExecutor) setupLogFile(logDir, command string) error {
	// 确保日志目录存在
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return fmt.Errorf("创建日志目录失败: %v", err)
	}

	// 生成日志文件名
	cmdName := filepath.Base(strings.Fields(command)[0])
	timestamp := time.Now().Format("20060102_150405")
	logFileName := fmt.Sprintf("%s_%s.log", cmdName, timestamp)
	logPath := filepath.Join(logDir, logFileName)

	// 创建日志文件
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return fmt.Errorf("创建日志文件失败: %v", err)
	}

	pe.logFile = logFile
	return nil
}

// Start 启动进程
func (pe *ProcessExecutor) Start() error {
	pe.mu.Lock()
	defer pe.mu.Unlock()

	if pe.running {
		return fmt.Errorf("进程已经在运行")
	}

	// 如果是空命令任务，直接标记为运行状态
	if pe.cmd == nil && len(pe.childProcessNames) > 0 {
		pe.running = true
		pe.startTime = time.Now()
		logging.Infof("空命令任务已启动: %s，将定时清理子进程: %v", pe.taskID, pe.childProcessNames)
		return nil
	}

	// 设置进程组（用于终止子进程）
	pe.setupProcessGroup()

	// 如果需要记录日志，设置输出管道
	if pe.logOutput {
		stdout, err := pe.cmd.StdoutPipe()
		if err != nil {
			return fmt.Errorf("创建stdout管道失败: %v", err)
		}
		pe.outputPipe = stdout

		stderr, err := pe.cmd.StderrPipe()
		if err != nil {
			return fmt.Errorf("创建stderr管道失败: %v", err)
		}
		pe.errorPipe = stderr
	}

	// 启动进程
	if err := pe.cmd.Start(); err != nil {
		return fmt.Errorf("启动进程失败: %v", err)
	}

	pe.running = true
	pe.startTime = time.Now()

	logging.Infof("进程已启动, PID: %d, 命令: %s", pe.cmd.Process.Pid, pe.cmd.String())

	// 记录PID到管理器
	if pe.pidManager != nil {
		pe.pidManager.RecordPIDWithConfig(pe.taskID, pe.cmd.Process.Pid, pe.isLauncher)
	}

	// 记录到简化管理器
	processName := "unknown"
	if pe.cmd != nil && pe.cmd.Path != "" {
		processName = filepath.Base(pe.cmd.Path)
	}
	pe.simpleManager.RecordProcess(pe.taskID, pe.cmd.Process.Pid, processName, pe.isLauncher)

	// 如果需要记录日志，启动日志收集goroutine
	if pe.logOutput {
		pe.wg.Add(2)
		go pe.collectOutput(pe.outputPipe, "STDOUT")
		go pe.collectOutput(pe.errorPipe, "STDERR")
	}

	// 启动进程监控goroutine
	pe.wg.Add(1)
	go pe.monitor()

	return nil
}

// setupProcessGroup 设置进程组 (平台特定实现在 executor_windows.go 和 executor_unix.go 中)
// forceKillWindows Windows特定的强制终止方法 (在 executor_windows.go 中实现)

// collectOutput 收集进程输出
func (pe *ProcessExecutor) collectOutput(pipe io.ReadCloser, prefix string) {
	defer pe.wg.Done()
	defer pipe.Close()

	scanner := bufio.NewScanner(pipe)
	for scanner.Scan() {
		line := scanner.Text()
		timestamp := time.Now().Format("2006-01-02 15:04:05")
		logLine := fmt.Sprintf("[%s] %s: %s\n", timestamp, prefix, line)

		// 写入日志文件
		if pe.logFile != nil {
			pe.logFile.WriteString(logLine)
		}

		// 输出到控制台（可选）
		logging.Debugf("进程输出 [%s]: %s", prefix, line)
	}

	if err := scanner.Err(); err != nil {
		logging.Errorf("读取进程输出失败: %v", err)
	}
}

// monitor 监控进程状态
func (pe *ProcessExecutor) monitor() {
	defer pe.wg.Done()

	// 等待进程结束
	err := pe.cmd.Wait()

	pe.mu.Lock()
	pe.running = false
	pid := pe.cmd.Process.Pid
	pe.mu.Unlock()

	// 标记主进程已退出（但保留记录以便子进程监控）
	if pe.pidManager != nil {
		pe.pidManager.MarkMainProcessExited(pe.taskID)
	}

	if err != nil {
		if pe.ctx.Err() == context.Canceled {
			logging.Infof("进程被主动终止, PID: %d", pid)
		} else {
			logging.Errorf("进程异常退出, PID: %d, 错误: %v", pid, err)
		}
	} else {
		logging.Infof("进程正常退出, PID: %d", pid)
	}

	// 关闭日志文件
	if pe.logFile != nil {
		pe.logFile.Close()
	}
}

// Stop 停止进程
func (pe *ProcessExecutor) Stop() error {
	pe.mu.Lock()
	defer pe.mu.Unlock()

	if !pe.running {
		return nil
	}

	// 如果是空命令任务，直接清理子进程
	if pe.cmd == nil && len(pe.childProcessNames) > 0 {
		logging.Infof("停止空命令任务，清理子进程: %s", pe.taskID)
		if err := pe.simpleManager.KillProcess(pe.taskID, pe.childProcessNames); err != nil {
			logging.Errorf("清理子进程失败: %v", err)
		}
		pe.running = false
		return nil
	}

	if pe.cmd.Process == nil {
		pe.running = false
		return nil
	}

	logging.Infof("正在停止进程, PID: %d", pe.cmd.Process.Pid)

	// 检查进程是否已经结束
	if pe.cmd.ProcessState != nil && pe.cmd.ProcessState.Exited() {
		logging.Infof("进程已经退出, PID: %d", pe.cmd.Process.Pid)
		pe.running = false
		return nil
	}

	// 取消上下文，这会终止进程
	pe.cancel()

	// 等待进程和相关goroutine结束
	done := make(chan struct{})
	go func() {
		pe.wg.Wait()
		close(done)
	}()

	// 设置超时（减少到5秒）
	select {
	case <-done:
		logging.Infof("进程已停止, PID: %d", pe.cmd.Process.Pid)
		pe.running = false
		return nil
	case <-time.After(5 * time.Second):
		// 超时后使用简化管理器强制终止
		logging.Warnf("进程停止超时，使用简化管理器强制终止, PID: %d", pe.cmd.Process.Pid)
		pe.running = false

		// 使用简化的进程管理器杀死进程
		if err := pe.simpleManager.KillProcess(pe.taskID, pe.childProcessNames); err != nil {
			logging.Errorf("简化管理器杀死进程失败: %v", err)

			// 回退到原有方法
			if forceErr := pe.forceKill(); forceErr != nil {
				logging.Errorf("回退方法也失败: %v", forceErr)
				return fmt.Errorf("进程无法终止: 简化管理器错误=%v, 回退方法错误=%v", err, forceErr)
			}
		}

		return nil
	}
}

// forceKill 强制终止进程
func (pe *ProcessExecutor) forceKill() error {
	if pe.cmd.Process == nil {
		return nil
	}

	logging.Warnf("强制终止进程, PID: %d", pe.cmd.Process.Pid)

	// 检查进程是否还存在
	if pe.cmd.ProcessState != nil && pe.cmd.ProcessState.Exited() {
		logging.Infof("进程已经退出, PID: %d", pe.cmd.Process.Pid)
		return nil
	}

	// 在Windows上使用特殊的终止方法
	if runtime.GOOS == "windows" {
		return pe.forceKillWindows()
	}

	// 其他平台使用标准方法
	err := pe.cmd.Process.Kill()
	if err != nil {
		// 如果进程已经不存在，不认为是错误
		if strings.Contains(err.Error(), "process already finished") ||
			strings.Contains(err.Error(), "invalid argument") ||
			strings.Contains(err.Error(), "no such process") {
			logging.Infof("进程已经结束, PID: %d", pe.cmd.Process.Pid)
			return nil
		}
		return fmt.Errorf("强制终止进程失败: %v", err)
	}

	return nil
}

// IsRunning 检查进程是否在运行
func (pe *ProcessExecutor) IsRunning() bool {
	pe.mu.RLock()
	defer pe.mu.RUnlock()
	return pe.running
}

// GetPID 获取进程ID
func (pe *ProcessExecutor) GetPID() int {
	pe.mu.RLock()
	defer pe.mu.RUnlock()

	if pe.cmd != nil && pe.cmd.Process != nil {
		return pe.cmd.Process.Pid
	}
	return 0
}

// GetStartTime 获取启动时间
func (pe *ProcessExecutor) GetStartTime() time.Time {
	pe.mu.RLock()
	defer pe.mu.RUnlock()
	return pe.startTime
}

// GetRunDuration 获取运行时长
func (pe *ProcessExecutor) GetRunDuration() time.Duration {
	pe.mu.RLock()
	defer pe.mu.RUnlock()

	if pe.running {
		return time.Since(pe.startTime)
	}
	return 0
}
