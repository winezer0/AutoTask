package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	// 创建context用于优雅关闭
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 设置信号处理
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)

	go func() {
		sig := <-c
		fmt.Printf("收到信号: %v，正在关闭程序...\n", sig)
		cancel()
	}()

	fmt.Println("程序已启动，按 Ctrl+C 退出")
	
	// 主循环
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			fmt.Println("收到关闭信号，程序正在退出...")
			return
		case <-ticker.C:
			fmt.Println("程序运行中...")
		}
	}
}
