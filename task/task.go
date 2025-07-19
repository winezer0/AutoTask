package task

import (
	"fmt"
	"time"

	"autotask/config"
)

// TaskState 任务状态
type TaskState int

const (
	TaskStateIdle    TaskState = iota // 空闲状态
	TaskStateRunning                  // 运行状态
	TaskStateStopped                  // 已停止状态
	TaskStateError                    // 错误状态
)

// String 返回任务状态的字符串表示
func (ts TaskState) String() string {
	switch ts {
	case TaskStateIdle:
		return "idle"
	case TaskStateRunning:
		return "running"
	case TaskStateStopped:
		return "stopped"
	case TaskStateError:
		return "error"
	default:
		return "unknown"
	}
}

// Task 任务结构体
type Task struct {
	ID          string                // 任务ID
	Config      *config.TaskConfig    // 任务配置
	State       TaskState             // 当前状态
	LastStart   time.Time             // 最后启动时间
	LastStop    time.Time             // 最后停止时间
	NextStart   time.Time             // 下次启动时间
	NextStop    time.Time             // 下次停止时间
	RunCount    int                   // 运行次数
	ErrorCount  int                   // 错误次数
	LastError   error                 // 最后一次错误
	PID         int                   // 进程ID
	
	// 回调函数
	OnStart     func() error          // 启动回调
	OnStop      func() error          // 停止回调
	OnError     func(error)           // 错误回调
}

// NewTask 创建新任务
func NewTask(id string, taskConfig *config.TaskConfig) *Task {
	return &Task{
		ID:     id,
		Config: taskConfig,
		State:  TaskStateIdle,
	}
}

// SetCallbacks 设置回调函数
func (t *Task) SetCallbacks(onStart, onStop func() error, onError func(error)) {
	t.OnStart = onStart
	t.OnStop = onStop
	t.OnError = onError
}

// Start 启动任务
func (t *Task) Start() error {
	if t.State == TaskStateRunning {
		return fmt.Errorf("任务 %s 已经在运行", t.ID)
	}

	t.State = TaskStateRunning
	t.LastStart = time.Now()
	t.RunCount++

	if t.OnStart != nil {
		if err := t.OnStart(); err != nil {
			t.State = TaskStateError
			t.ErrorCount++
			t.LastError = err
			
			if t.OnError != nil {
				t.OnError(err)
			}
			
			return fmt.Errorf("启动任务 %s 失败: %v", t.ID, err)
		}
	}

	return nil
}

// Stop 停止任务
func (t *Task) Stop() error {
	if t.State != TaskStateRunning {
		return nil // 任务未运行，无需停止
	}

	t.State = TaskStateStopped
	t.LastStop = time.Now()

	if t.OnStop != nil {
		if err := t.OnStop(); err != nil {
			t.State = TaskStateError
			t.ErrorCount++
			t.LastError = err
			
			if t.OnError != nil {
				t.OnError(err)
			}
			
			return fmt.Errorf("停止任务 %s 失败: %v", t.ID, err)
		}
	}

	return nil
}

// Reset 重置任务状态
func (t *Task) Reset() {
	t.State = TaskStateIdle
	t.LastError = nil
}

// IsRunning 检查任务是否在运行
func (t *Task) IsRunning() bool {
	return t.State == TaskStateRunning
}

// IsIdle 检查任务是否空闲
func (t *Task) IsIdle() bool {
	return t.State == TaskStateIdle
}

// HasError 检查任务是否有错误
func (t *Task) HasError() bool {
	return t.State == TaskStateError
}

// GetRunDuration 获取运行时长
func (t *Task) GetRunDuration() time.Duration {
	if t.State == TaskStateRunning && !t.LastStart.IsZero() {
		return time.Since(t.LastStart)
	}
	
	if !t.LastStart.IsZero() && !t.LastStop.IsZero() {
		return t.LastStop.Sub(t.LastStart)
	}
	
	return 0
}

// GetInfo 获取任务信息
func (t *Task) GetInfo() map[string]interface{} {
	info := map[string]interface{}{
		"id":           t.ID,
		"name":         t.Config.TaskName,
		"command":      t.Config.RunCmd,
		"state":        t.State.String(),
		"run_count":    t.RunCount,
		"error_count":  t.ErrorCount,
		"pid":          t.PID,
		"log_enabled":  t.Config.LogNeed,
	}

	if !t.LastStart.IsZero() {
		info["last_start"] = t.LastStart.Format("2006-01-02 15:04:05")
	}

	if !t.LastStop.IsZero() {
		info["last_stop"] = t.LastStop.Format("2006-01-02 15:04:05")
	}

	if !t.NextStart.IsZero() {
		info["next_start"] = t.NextStart.Format("2006-01-02 15:04:05")
	}

	if !t.NextStop.IsZero() {
		info["next_stop"] = t.NextStop.Format("2006-01-02 15:04:05")
	}

	if t.State == TaskStateRunning {
		info["duration"] = t.GetRunDuration().String()
	}

	if t.LastError != nil {
		info["last_error"] = t.LastError.Error()
	}

	// 添加配置信息
	info["start_time"] = t.Config.StartTime
	if t.Config.EndTime != "" {
		info["end_time"] = t.Config.EndTime
	}
	if t.Config.RunTime != "" {
		info["run_time"] = t.Config.RunTime
	}

	return info
}

// UpdateNextTimes 更新下次执行时间
func (t *Task) UpdateNextTimes(nextStart, nextStop time.Time) {
	t.NextStart = nextStart
	t.NextStop = nextStop
}

// SetPID 设置进程ID
func (t *Task) SetPID(pid int) {
	t.PID = pid
}

// GetPID 获取进程ID
func (t *Task) GetPID() int {
	return t.PID
}

// ShouldStart 检查是否应该启动任务
func (t *Task) ShouldStart(now time.Time) bool {
	return t.State == TaskStateIdle && 
		   !t.NextStart.IsZero() && 
		   now.After(t.NextStart)
}

// ShouldStop 检查是否应该停止任务
func (t *Task) ShouldStop(now time.Time) bool {
	if t.State != TaskStateRunning {
		return false
	}

	// 检查是否达到运行时长限制
	if t.Config.HasRunTime() {
		duration, err := t.Config.GetRunDuration()
		if err == nil && duration > 0 {
			if time.Since(t.LastStart) >= duration {
				return true
			}
		}
	}

	// 检查是否到达停止时间
	if !t.NextStop.IsZero() && now.After(t.NextStop) {
		return true
	}

	return false
}

// Clone 克隆任务（用于创建副本）
func (t *Task) Clone() *Task {
	newTask := &Task{
		ID:         t.ID,
		Config:     t.Config, // 配置共享
		State:      TaskStateIdle,
		OnStart:    t.OnStart,
		OnStop:     t.OnStop,
		OnError:    t.OnError,
	}
	
	return newTask
}
