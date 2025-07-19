package scheduler

import (
	"context"
	"fmt"
	"sync"
	"time"

	"autotask/logging"
)

// TaskScheduler 任务调度器
type TaskScheduler struct {
	mu      sync.RWMutex
	jobs    map[string]*ScheduledJob
	running bool
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// ScheduledJob 调度任务
type ScheduledJob struct {
	ID          string
	Name        string
	StartCron   *CronExpression
	EndCron     *CronExpression
	RunDuration time.Duration
	OnStart     func() error
	OnStop      func() error

	// 运行状态
	isRunning bool
	lastStart time.Time
	nextStart time.Time
	nextEnd   time.Time
	stopTimer *time.Timer
	mu        sync.RWMutex
}

// NewTaskScheduler 创建新的任务调度器
func NewTaskScheduler() *TaskScheduler {
	ctx, cancel := context.WithCancel(context.Background())
	return &TaskScheduler{
		jobs:   make(map[string]*ScheduledJob),
		ctx:    ctx,
		cancel: cancel,
	}
}

// AddJob 添加调度任务
func (s *TaskScheduler) AddJob(id, name, startCron, endCron string, runDuration time.Duration, onStart, onStop func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// 解析开始时间cron表达式
	startCronExpr, err := ParseCron(startCron)
	if err != nil {
		return fmt.Errorf("解析开始时间cron表达式失败: %v", err)
	}

	if err := startCronExpr.IsValid(); err != nil {
		return fmt.Errorf("开始时间cron表达式无效: %v", err)
	}

	var endCronExpr *CronExpression
	if endCron != "" {
		endCronExpr, err = ParseCron(endCron)
		if err != nil {
			return fmt.Errorf("解析结束时间cron表达式失败: %v", err)
		}

		if err := endCronExpr.IsValid(); err != nil {
			return fmt.Errorf("结束时间cron表达式无效: %v", err)
		}
	}

	job := &ScheduledJob{
		ID:          id,
		Name:        name,
		StartCron:   startCronExpr,
		EndCron:     endCronExpr,
		RunDuration: runDuration,
		OnStart:     onStart,
		OnStop:      onStop,
	}

	// 计算下次执行时间
	now := time.Now()
	job.nextStart, err = startCronExpr.NextTime(now)
	if err != nil {
		return fmt.Errorf("计算下次执行时间失败: %v", err)
	}

	if endCronExpr != nil {
		job.nextEnd, err = endCronExpr.NextTime(now)
		if err != nil {
			return fmt.Errorf("计算下次结束时间失败: %v", err)
		}
	}

	s.jobs[id] = job
	logging.Infof("添加调度任务: %s, 下次执行时间: %s", name, job.nextStart.Format("2006-01-02 15:04:05"))

	return nil
}

// RemoveJob 移除调度任务
func (s *TaskScheduler) RemoveJob(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	job, exists := s.jobs[id]
	if !exists {
		return fmt.Errorf("任务不存在: %s", id)
	}

	// 如果任务正在运行，先停止它
	if job.isRunning {
		if err := job.stop(); err != nil {
			logging.Errorf("停止任务失败: %v", err)
		}
	}

	delete(s.jobs, id)
	logging.Infof("移除调度任务: %s", job.Name)

	return nil
}

// Start 启动调度器
func (s *TaskScheduler) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.running {
		return fmt.Errorf("调度器已经在运行")
	}

	s.running = true
	s.wg.Add(1)
	go s.run()

	logging.Info("任务调度器已启动")
	return nil
}

// Stop 停止调度器
func (s *TaskScheduler) Stop() error {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return nil
	}
	s.running = false
	s.mu.Unlock()

	s.cancel()
	s.wg.Wait()

	// 停止所有正在运行的任务
	s.mu.Lock()
	for _, job := range s.jobs {
		if job.isRunning {
			if err := job.stop(); err != nil {
				logging.Errorf("停止任务失败: %v", err)
			}
		}
	}
	s.mu.Unlock()

	logging.Info("任务调度器已停止")
	return nil
}

// run 调度器主循环
func (s *TaskScheduler) run() {
	defer s.wg.Done()

	// 使用秒级检查以支持6字段cron表达式
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-s.ctx.Done():
			return
		case now := <-ticker.C:
			s.checkJobs(now)
		}
	}
}

// checkJobs 检查并执行到期的任务
func (s *TaskScheduler) checkJobs(now time.Time) {
	s.mu.RLock()
	jobs := make([]*ScheduledJob, 0, len(s.jobs))
	for _, job := range s.jobs {
		jobs = append(jobs, job)
	}
	s.mu.RUnlock()

	for _, job := range jobs {
		job.mu.Lock()

		// 检查是否需要启动任务
		if !job.isRunning && !job.nextStart.IsZero() && now.After(job.nextStart) {
			if err := job.start(); err != nil {
				logging.Errorf("启动任务失败 %s: %v", job.Name, err)
			} else {
				// 计算下次启动时间
				nextStart, err := job.StartCron.NextTime(now)
				if err != nil {
					logging.Errorf("计算下次启动时间失败 %s: %v", job.Name, err)
				} else {
					job.nextStart = nextStart
				}
			}
		}

		// 检查是否需要停止任务（基于结束时间）
		if job.isRunning && job.EndCron != nil && !job.nextEnd.IsZero() && now.After(job.nextEnd) {
			if err := job.stop(); err != nil {
				logging.Errorf("停止任务失败 %s: %v", job.Name, err)
			} else {
				// 计算下次结束时间
				nextEnd, err := job.EndCron.NextTime(now)
				if err != nil {
					logging.Errorf("计算下次结束时间失败 %s: %v", job.Name, err)
				} else {
					job.nextEnd = nextEnd
				}
			}
		}

		job.mu.Unlock()
	}
}

// start 启动任务
func (job *ScheduledJob) start() error {
	if job.isRunning {
		return nil
	}

	logging.Infof("启动任务: %s", job.Name)

	if err := job.OnStart(); err != nil {
		return fmt.Errorf("启动任务回调失败: %v", err)
	}

	job.isRunning = true
	job.lastStart = time.Now()

	// 如果设置了运行时长，启动定时器
	if job.RunDuration > 0 {
		job.stopTimer = time.AfterFunc(job.RunDuration, func() {
			job.mu.Lock()
			defer job.mu.Unlock()

			if job.isRunning {
				if err := job.stop(); err != nil {
					logging.Errorf("定时停止任务失败 %s: %v", job.Name, err)
				}
			}
		})
	}

	return nil
}

// stop 停止任务
func (job *ScheduledJob) stop() error {
	if !job.isRunning {
		return nil
	}

	logging.Infof("停止任务: %s", job.Name)

	// 取消定时器
	if job.stopTimer != nil {
		job.stopTimer.Stop()
		job.stopTimer = nil
	}

	if err := job.OnStop(); err != nil {
		logging.Errorf("停止任务回调失败: %v", err)
	}

	job.isRunning = false
	return nil
}

// GetJobStatus 获取任务状态
func (s *TaskScheduler) GetJobStatus(id string) (map[string]interface{}, error) {
	s.mu.RLock()
	job, exists := s.jobs[id]
	s.mu.RUnlock()

	if !exists {
		return nil, fmt.Errorf("任务不存在: %s", id)
	}

	job.mu.RLock()
	defer job.mu.RUnlock()

	status := map[string]interface{}{
		"id":         job.ID,
		"name":       job.Name,
		"running":    job.isRunning,
		"last_start": job.lastStart,
		"next_start": job.nextStart,
	}

	if job.EndCron != nil {
		status["next_end"] = job.nextEnd
	}

	return status, nil
}
