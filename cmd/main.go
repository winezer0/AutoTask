package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jessevdk/go-flags"

	"autotask/config"
	"autotask/logging"
	"autotask/task"
)

// 版本信息
const (
	AppName    = "AutoTask"
	AppVersion = "1.0.0"
	AppDesc    = "跨平台定时任务执行和终止工具"
)

// 命令行参数结构体
type Options struct {
	ConfigFile    string `short:"c" long:"config" description:"配置文件路径" default:"config.yaml"`
	LogLevel      string `short:"l" long:"log-level" description:"日志级别 (debug/info/warn/error)" default:"info"`
	LogFile       string `short:"f" long:"log-file" description:"日志文件路径（为空则不写入文件）"`
	ConsoleFormat string `short:"o" long:"console-format" description:"控制台日志格式 (T=时间,L=级别,C=调用者,M=消息,F=函数)" default:"TLCM"`
	ShowVersion   bool   `short:"v" long:"version" description:"显示版本信息"`

	DaemonMode bool `short:"d" long:"daemon" description:"以守护进程模式运行"`
}

func main() {
	var opts Options

	// 解析命令行参数
	parser := flags.NewParser(&opts, flags.Default)
	parser.Usage = "[选项]"

	// 自定义帮助信息
	parser.LongDescription = fmt.Sprintf(`%s v%s - %s

示例:
  %s -c config.yaml                    # 使用指定配置文件运行
  %s -d -f app.log                     # 以守护进程模式运行并记录日志
  %s -l debug -o TLCM                  # 调试模式运行

控制台日志格式说明:
  T = 时间, L = 级别, C = 调用者, M = 消息, F = 函数
  例如: TLCM 表示显示时间、级别、调用者和消息

注意: 如果指定的配置文件不存在，程序会自动创建默认配置文件`,
		AppName, AppVersion, AppDesc,
		os.Args[0], os.Args[0], os.Args[0])

	_, err := parser.Parse()
	if err != nil {
		if flagsErr, ok := err.(*flags.Error); ok && flagsErr.Type == flags.ErrHelp {
			os.Exit(0)
		}
		fmt.Printf("解析命令行参数失败: %v\n", err)
		os.Exit(1)
	}

	// 显示版本信息
	if opts.ShowVersion {
		fmt.Printf("%s v%s - %s\n", AppName, AppVersion, AppDesc)
		os.Exit(0)
	}

	// 初始化日志记录器
	logCfg := logging.NewLogConfig(opts.LogLevel, opts.LogFile, opts.ConsoleFormat)
	if err := logging.InitLogger(logCfg); err != nil {
		// 这里不能使用logging，因为还没初始化
		fmt.Printf("初始化日志失败: %v\n", err)
		os.Exit(1)
	}
	defer logging.Sync()

	logging.Infof("%s v%s 启动", AppName, AppVersion)

	// 加载配置文件
	cfg, err := config.LoadConfig(opts.ConfigFile)
	if err != nil {
		logging.Fatalf("加载配置文件失败: %v", err)
	}

	logging.Infof("成功加载配置文件: %s", opts.ConfigFile)

	// 创建日志目录
	logDir := filepath.Join(filepath.Dir(opts.ConfigFile), "logs")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		logging.Errorf("创建日志目录失败: %v", err)
		logDir = "" // 禁用任务日志
	}

	// 创建任务管理器
	taskManager := task.NewTaskManager(logDir)

	// 加载任务配置
	if err := taskManager.LoadConfig(cfg); err != nil {
		logging.Fatalf("加载任务配置失败: %v", err)
	}

	// 启动任务管理器
	if err := taskManager.Start(); err != nil {
		logging.Fatalf("启动任务管理器失败: %v", err)
	}

	// 创建context用于优雅关闭
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 设置信号处理
	setupSignalHandler(cancel)

	// 如果是守护进程模式，持续运行
	if opts.DaemonMode {
		logging.Info("以守护进程模式运行")
		runDaemon(ctx, taskManager)
	} else {
		logging.Info("以交互模式运行，按 Ctrl+C 退出")
		runInteractive(ctx, taskManager)
	}

	// 停止任务管理器（带超时）
	logging.Info("正在停止任务管理器...")
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer stopCancel()

	done := make(chan error, 1)
	go func() {
		done <- taskManager.Stop()
	}()

	select {
	case err := <-done:
		if err != nil {
			logging.Errorf("停止任务管理器失败: %v", err)
		} else {
			logging.Info("任务管理器已成功停止")
		}
	case <-stopCtx.Done():
		logging.Warnf("停止任务管理器超时，强制退出")
	}

	logging.Info("程序已退出")
}

// setupSignalHandler 设置信号处理
func setupSignalHandler(cancel context.CancelFunc) {
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)

	go func() {
		sig := <-c
		logging.Infof("收到信号: %v，正在关闭程序...", sig)

		// 取消context，触发优雅关闭
		cancel()
	}()
}

// runDaemon 守护进程模式运行
func runDaemon(ctx context.Context, taskManager *task.TaskManager) {
	// 定期输出状态信息
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			logging.Info("收到关闭信号，守护进程正在退出...")
			return
		case <-ticker.C:
			counts := taskManager.GetTaskCount()
			logging.Infof("任务状态统计 - 总计: %d, 运行中: %d, 空闲: %d, 已停止: %d, 错误: %d",
				counts["total"], counts["running"], counts["idle"], counts["stopped"], counts["error"])
		}
	}
}

// runInteractive 交互模式运行
func runInteractive(ctx context.Context, taskManager *task.TaskManager) {
	// 定期显示状态信息
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	fmt.Println("\n=== AutoTask 运行状态 ===")
	fmt.Println("按 Ctrl+C 退出程序")
	fmt.Println("========================")

	for {
		select {
		case <-ctx.Done():
			fmt.Println("\n收到关闭信号，程序正在退出...")
			return
		case <-ticker.C:
			showTaskStatus(taskManager)
		}
	}
}

// showTaskStatus 显示任务状态
func showTaskStatus(taskManager *task.TaskManager) {
	counts := taskManager.GetTaskCount()
	allTasks := taskManager.GetAllTasksInfo()

	fmt.Printf("\n[%s] 任务状态统计:\n", time.Now().Format("2006-01-02 15:04:05"))
	fmt.Printf("  总计: %d | 运行中: %d | 空闲: %d | 已停止: %d | 错误: %d\n",
		counts["total"], counts["running"], counts["idle"], counts["stopped"], counts["error"])

	if counts["running"] > 0 {
		fmt.Println("\n运行中的任务:")
		for _, info := range allTasks {
			if state, ok := info["state"].(string); ok && state == "running" {
				name := info["name"].(string)
				pid := info["pid"].(int)
				duration := ""
				if d, ok := info["duration"].(string); ok {
					duration = d
				}
				fmt.Printf("  - %s (PID: %d, 运行时长: %s)\n", name, pid, duration)
			}
		}
	}

	if counts["error"] > 0 {
		fmt.Println("\n错误任务:")
		for _, info := range allTasks {
			if state, ok := info["state"].(string); ok && state == "error" {
				name := info["name"].(string)
				lastError := ""
				if err, ok := info["last_error"].(string); ok {
					lastError = err
				}
				fmt.Printf("  - %s: %s\n", name, lastError)
			}
		}
	}

	fmt.Println()
}
