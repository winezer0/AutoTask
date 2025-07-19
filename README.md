# AutoTask

跨平台定时任务执行和终止工具，使用Go语言开发。

## 功能特性

- **跨平台支持**: 支持Windows和Linux x64平台
- **Cron调度**: 支持5字段（分钟级）和6字段（秒级）cron格式，提供用户友好的描述显示
- **多种停止条件**: 支持基于时间和运行时长的任务终止
- **进程管理**: 健壮的进程生命周期管理和日志记录
- **YAML配置**: 简单易用的配置文件格式，自动生成默认配置
- **结构化日志**: 全面的日志记录，支持可配置的级别和格式
- **友好的命令行**: 使用go-flags库，支持长短参数和自动帮助生成
- **定时状态报告**: 主程序定时检查和报告任务运行状态
- **无CGO依赖**: 纯Go实现，便于部署

## 快速开始

### 1. 下载或构建

#### 方式A: 从源码构建
```bash
# Windows
build.bat

# Linux/macOS
./build.sh
```

#### 方式B: 使用预构建的二进制文件
从发布页面下载。

### 2. 创建配置文件

```bash
# 创建示例配置文件
./autotask -create-example
```

### 3. 运行

```bash
# 使用默认配置运行
./autotask

# 使用自定义配置运行
./autotask -config=myconfig.yaml

# 以守护进程模式运行并记录日志
./autotask -daemon -log-file=autotask.log
```

## 配置文件格式

```yaml
tasks:
  - taskname: "示例任务1"
    run_cmd: "notepad.exe"
    start_time: "*/1 * * * *"  # 每分钟执行一次
    run_time: "5s"             # 运行5秒后停止
    end_time: ""               # 不设置结束时间
    log_need: true

  - taskname: "示例任务2"
    run_cmd: "ping google.com"
    start_time: "0 */2 * * *"  # 每2小时执行一次
    end_time: "30 */2 * * *"   # 每2小时的30分钟停止
    run_time: ""               # 不限制运行时长
    log_need: false
```

### 配置字段说明

- `taskname`: 任务标识符（必填）
- `run_cmd`: 要执行的命令（必填）
- `start_time`: 启动时间的Cron表达式（必填）
- `end_time`: 停止时间的Cron表达式（可选）
- `run_time`: 运行时长（Go时间格式，可选）
- `log_need`: 是否记录任务输出日志（布尔值）

### Cron格式说明

AutoTask支持两种Cron格式：

#### 5字段格式（分钟级精度）
```
分钟 小时 日 月 星期
0-59 0-23 1-31 1-12 0-6 (0=星期日)
```

#### 6字段格式（秒级精度）
```
秒   分钟 小时 日 月 星期
0-59 0-59 0-23 1-31 1-12 0-6 (0=星期日)
```

特殊字符:
- `*`: 匹配任何值
- `*/n`: 每n个单位执行一次
- `n-m`: 范围，从n到m
- `n,m`: 值列表

#### 5字段示例:
- `0 0 * * *`: 每天午夜
- `*/15 * * * *`: 每15分钟
- `0 9-17 * * 1-5`: 工作日上午9点到下午5点
- `0 0 1 * *`: 每月1号午夜

#### 6字段示例:
- `0 0 0 * * *`: 每天午夜（精确到秒）
- `*/10 * * * * *`: 每10秒执行一次
- `30 */1 * * * *`: 每分钟的第30秒执行
- `0 */30 * * * *`: 每30分钟的第0秒执行

## 命令行选项

使用go-flags库进行参数解析，支持长参数和短参数（缩写）：

```
用法: autotask [选项]

选项:
  -c, --config          配置文件路径 (默认: config.yaml)
  -l, --log-level       日志级别 (debug/info/warn/error) (默认: info)
  -f, --log-file        日志文件路径 (为空则不写入文件)
  -o, --console-format  控制台日志格式 (T=时间,L=级别,C=调用者,M=消息,F=函数) (默认: TLCM)
  -v, --version         显示版本信息
  -e, --create-example  创建示例配置文件
  -d, --daemon          以守护进程模式运行
  -h, --help            显示帮助信息
```

### 使用示例

```bash
# 使用短参数
./autotask -c myconfig.yaml -l debug -d

# 使用长参数
./autotask --config=myconfig.yaml --log-level=debug --daemon

# 混合使用
./autotask -c config.yaml --daemon -f autotask.log

# 显示版本
./autotask -v

# 创建示例配置
./autotask -e

# 显示帮助
./autotask -h
```

## 技术架构

### 核心技术栈

- **编程语言**: Go 1.19+
- **命令行解析**: [go-flags](https://github.com/jessevdk/go-flags) - 支持长短参数的命令行解析库
- **配置解析**: [gopkg.in/yaml.v3](https://gopkg.in/yaml.v3) - YAML配置文件解析
- **日志系统**: [go.uber.org/zap](https://go.uber.org/zap) - 高性能结构化日志库
- **进程管理**: Go标准库 `os/exec` - 跨平台进程启动和管理
- **定时调度**: 自实现的Cron表达式解析器 - 支持标准Linux cron格式
- **配置嵌入**: Go 1.16+ `embed` 包 - 将默认配置文件嵌入到二进制文件中

### 模块架构

```
AutoTask/
├── cmd/                    # 主程序入口
│   └── main.go            # 使用go-flags进行命令行解析
├── config/                 # 配置模块
│   ├── config.go          # 配置结构体和Cron描述解析
│   └── parser.go          # YAML解析和自动配置生成
├── scheduler/              # 自实现Cron调度模块
│   ├── cron.go            # Cron表达式解析器
│   └── scheduler.go       # 任务调度器
├── process/                # 跨平台进程管理模块
│   ├── executor.go        # 进程执行器（主要逻辑）
│   ├── executor_windows.go # Windows特定实现
│   ├── executor_unix.go   # Unix/Linux特定实现
│   └── manager.go         # 进程管理器
├── task/                   # 任务管理模块
│   ├── task.go            # 任务结构体和状态管理
│   └── manager.go         # 任务管理器，定时状态检查
├── logging/                # 基于zap的日志模块
│   └── logger.go          # 日志配置和封装
├── embeds/                 # 嵌入资源模块
│   ├── embeds.go          # 使用embed包嵌入默认配置
│   └── config.yaml        # 默认配置文件模板
├── build.bat              # Windows构建脚本
├── build.sh               # Linux构建脚本
└── README.md
```

### 关键特性实现

1. **跨平台进程管理**: 使用Go标准库`os/exec`包，通过平台特定的构建标签实现Windows和Unix的差异化处理
2. **Cron调度**: 自实现的Cron解析器，支持标准5字段格式，提供用户友好的中文描述
3. **配置自动生成**: 使用Go 1.16+的embed包将默认配置嵌入二进制文件，首次运行时自动生成
4. **定时状态监控**: 主程序每30秒输出任务状态报告，每5秒检查进程状态
5. **结构化日志**: 基于zap的高性能日志系统，支持多种输出格式和级别

## 构建说明

### 前置要求

- Go 1.19 或更高版本
- 无需CGO依赖

### 构建脚本

#### Windows
```cmd
build.bat
```

#### Linux/macOS
```bash
chmod +x build.sh
./build.sh
```

两个脚本都会创建:
- `build/autotask_windows_x64.exe` (Windows可执行文件)
- `build/autotask_linux_x64` (Linux可执行文件)

### 手动构建

```bash
# Windows
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o autotask_windows.exe cmd/main.go

# Linux
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o autotask_linux cmd/main.go
```

## 使用示例

### 每日备份任务
```yaml
tasks:
  - taskname: "每日备份"
    run_cmd: "/usr/local/bin/backup.sh"
    start_time: "0 2 * * *"    # 每天凌晨2点
    run_time: "2h"             # 最多运行2小时
    end_time: ""
    log_need: true
```

### 系统监控
```yaml
tasks:
  - taskname: "系统监控"
    run_cmd: "python3 /opt/monitor/check.py"
    start_time: "*/5 * * * *"  # 每5分钟执行一次
    run_time: "30s"            # 最多运行30秒
    end_time: ""
    log_need: true
```

### 周报生成
```yaml
tasks:
  - taskname: "周报生成"
    run_cmd: "generate_report.exe"
    start_time: "0 9 * * 1"    # 每周一上午9点
    end_time: "0 17 * * 1"     # 每周一下午5点
    run_time: ""
    log_need: true
```

## 更多配置示例

### Windows定时任务
```yaml
tasks:
  - taskname: "清理临时文件"
    run_cmd: "del /q /s C:\\temp\\*.*"
    start_time: "0 3 * * *"    # 每天凌晨3点
    run_time: "10m"            # 最多运行10分钟
    end_time: ""
    log_need: true

  - taskname: "启动记事本测试"
    run_cmd: "notepad.exe"
    start_time: "*/2 * * * *"  # 每2分钟启动一次
    run_time: "30s"            # 运行30秒后关闭
    end_time: ""
    log_need: false
```

### Linux定时任务
```yaml
tasks:
  - taskname: "日志轮转"
    run_cmd: "/usr/sbin/logrotate /etc/logrotate.conf"
    start_time: "0 0 * * *"    # 每天午夜
    run_time: "5m"             # 最多运行5分钟
    end_time: ""
    log_need: true

  - taskname: "磁盘空间检查"
    run_cmd: "df -h | grep -E '(8[0-9]|9[0-9])%'"
    start_time: "*/30 * * * *" # 每30分钟检查一次
    run_time: "10s"            # 运行10秒
    end_time: ""
    log_need: true
```

## 高级功能

### 任务停止策略

1. **基于时间停止**: 使用 `end_time` 字段设置具体的停止时间
2. **基于运行时长停止**: 使用 `run_time` 字段设置最大运行时长
3. **组合停止条件**: 可以同时设置 `end_time` 和 `run_time`，哪个条件先满足就先停止

### 日志管理

- **任务日志**: 每个任务可以独立控制是否记录输出日志
- **系统日志**: 程序运行日志，支持不同级别和格式
- **日志文件**: 支持将日志输出到文件，便于长期运行和问题排查

### 守护进程模式

```bash
# 后台运行，日志输出到文件
./autotask -daemon -log-file=autotask.log -log-level=info

# 调试模式运行
./autotask -log-level=debug -console-format=TLCMF
```

## 故障排除

### 常见问题

1. **任务不执行**: 检查cron表达式格式是否正确
2. **进程无法启动**: 检查命令路径和权限
3. **任务无法停止**: 检查进程是否响应终止信号
4. **日志文件过大**: 建议配置日志轮转

### 调试技巧

```bash
# 启用详细日志
./autotask -log-level=debug

# 测试配置文件
./autotask -config=test.yaml -log-level=debug

# 查看任务状态（交互模式）
./autotask -console-format=TLCM
```

## 许可证

MIT License

## 贡献

1. Fork 本仓库
2. 创建功能分支
3. 提交更改
4. 推送到分支
5. 创建 Pull Request

## 技术支持

如果您在使用过程中遇到问题，请：

1. 查看本文档的故障排除部分
2. 检查日志文件中的错误信息
3. 在GitHub上提交Issue，包含详细的错误信息和配置文件
根据配置文件设置 自动执行和停止任务
