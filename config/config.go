package config

import (
	"fmt"
	"strings"
	"time"
)

// TaskConfig 单个任务配置
type TaskConfig struct {
	TaskName       string   `yaml:"taskname"`        // 任务名称
	RunCmd         string   `yaml:"run_cmd"`         // 程序启动命令或启动二进制程序路径
	StartTime      string   `yaml:"start_time"`      // 开始时间，使用cron格式
	EndTime        string   `yaml:"end_time"`        // 停止时间，使用cron格式，可为空
	RunTime        string   `yaml:"run_time"`        // 运行时长，使用Go时间格式，可为空
	LogNeed        bool     `yaml:"log_need"`        // 是否记录日志
	ChildProcesses []string `yaml:"child_processes"` // 可能生成的子进程名列表（可选）
	IsLauncher     bool     `yaml:"is_launcher"`     // 是否为启动器进程（启动后立即退出，生成子进程）
}

// Config 应用程序配置
type Config struct {
	Tasks []TaskConfig `yaml:"tasks"` // 任务列表
}

// AppConfig 应用程序运行时配置
type AppConfig struct {
	ConfigFile    string // 配置文件路径
	LogLevel      string // 日志级别
	LogFile       string // 日志文件路径
	ConsoleFormat string // 控制台输出格式
}

// Validate 验证任务配置的有效性
func (tc *TaskConfig) Validate() error {
	if tc.TaskName == "" {
		return fmt.Errorf("任务名称不能为空")
	}

	// 如果run_cmd为空，必须指定child_processes用于清理
	if tc.RunCmd == "" {
		if len(tc.ChildProcesses) == 0 {
			return fmt.Errorf("任务 %s: 当run_cmd为空时，必须指定child_processes用于清理", tc.TaskName)
		}
		// 空命令任务必须标记为启动器类型（用于清理子进程）
		if !tc.IsLauncherProcess() {
			return fmt.Errorf("任务 %s: 当run_cmd为空时，必须设置is_launcher为true", tc.TaskName)
		}
	}

	if tc.StartTime == "" {
		return fmt.Errorf("任务 %s: 开始时间不能为空", tc.TaskName)
	}

	// 验证运行时长格式
	if tc.RunTime != "" {
		if _, err := time.ParseDuration(tc.RunTime); err != nil {
			return fmt.Errorf("任务 %s: 运行时长格式无效 (%s): %v", tc.TaskName, tc.RunTime, err)
		}
	}

	return nil
}

// Validate 验证配置的有效性
func (c *Config) Validate() error {
	if len(c.Tasks) == 0 {
		return fmt.Errorf("至少需要配置一个任务")
	}

	// 检查任务名称是否重复
	taskNames := make(map[string]bool)
	for _, task := range c.Tasks {
		if err := task.Validate(); err != nil {
			return err
		}

		if taskNames[task.TaskName] {
			return fmt.Errorf("任务名称重复: %s", task.TaskName)
		}
		taskNames[task.TaskName] = true
	}

	return nil
}

// GetRunDuration 获取任务运行时长
func (tc *TaskConfig) GetRunDuration() (time.Duration, error) {
	if tc.RunTime == "" {
		return 0, nil
	}
	return time.ParseDuration(tc.RunTime)
}

// HasEndTime 检查是否设置了结束时间
func (tc *TaskConfig) HasEndTime() bool {
	return tc.EndTime != ""
}

// HasRunTime 检查是否设置了运行时长
func (tc *TaskConfig) HasRunTime() bool {
	return tc.RunTime != ""
}

// IsLauncherProcess 检查是否为启动器进程
func (tc *TaskConfig) IsLauncherProcess() bool {
	return tc.IsLauncher
}

// ValidateCron 验证并返回Cron表达式的用户友好描述
func (tc *TaskConfig) ValidateCron() (string, error) {
	return ParseCronDescription(tc.StartTime)
}

// ValidateEndCron 验证并返回结束时间Cron表达式的用户友好描述
func (tc *TaskConfig) ValidateEndCron() (string, error) {
	if tc.EndTime == "" {
		return "", nil
	}
	return ParseCronDescription(tc.EndTime)
}

// ParseCronDescription 解析Cron表达式并返回用户友好的描述
func ParseCronDescription(cronExpr string) (string, error) {
	fields := strings.Fields(cronExpr)

	var second, minute, hour, day, month, weekday string
	var hasSeconds bool

	if len(fields) == 5 {
		// 5字段格式：分钟 小时 日 月 星期
		hasSeconds = false
		second = "0"
		minute = fields[0]
		hour = fields[1]
		day = fields[2]
		month = fields[3]
		weekday = fields[4]
	} else if len(fields) == 6 {
		// 6字段格式：秒 分钟 小时 日 月 星期
		hasSeconds = true
		second = fields[0]
		minute = fields[1]
		hour = fields[2]
		day = fields[3]
		month = fields[4]
		weekday = fields[5]
	} else {
		return "", fmt.Errorf("cron表达式必须包含5个或6个字段，当前为%d个字段: %s", len(fields), cronExpr)
	}

	// 构建描述
	var parts []string

	// 处理频率
	if hasSeconds && second == "*" && minute == "*" && hour == "*" && day == "*" && month == "*" && weekday == "*" {
		return "每秒执行", nil
	} else if !hasSeconds && minute == "*" && hour == "*" && day == "*" && month == "*" && weekday == "*" {
		return "每分钟执行", nil
	}

	// 处理秒
	if hasSeconds && second != "*" {
		if strings.HasPrefix(second, "*/") {
			interval := strings.TrimPrefix(second, "*/")
			if interval == "1" {
				parts = append(parts, "每秒")
			} else {
				parts = append(parts, fmt.Sprintf("每%s秒", interval))
			}
		} else if second != "0" {
			parts = append(parts, fmt.Sprintf("第%s秒", second))
		}
	}

	// 处理分钟间隔
	if strings.HasPrefix(minute, "*/") {
		interval := strings.TrimPrefix(minute, "*/")
		if interval == "1" {
			parts = append(parts, "每分钟")
		} else {
			parts = append(parts, fmt.Sprintf("每%s分钟", interval))
		}
	} else if minute != "*" {
		parts = append(parts, fmt.Sprintf("第%s分钟", minute))
	}

	// 处理小时
	if strings.HasPrefix(hour, "*/") {
		interval := strings.TrimPrefix(hour, "*/")
		if interval == "1" {
			parts = append(parts, "每小时")
		} else {
			parts = append(parts, fmt.Sprintf("每%s小时", interval))
		}
	} else if hour != "*" {
		if strings.Contains(hour, "-") {
			rangeParts := strings.Split(hour, "-")
			if len(rangeParts) == 2 {
				parts = append(parts, fmt.Sprintf("%s点到%s点", rangeParts[0], rangeParts[1]))
			}
		} else if strings.Contains(hour, ",") {
			hours := strings.Split(hour, ",")
			parts = append(parts, fmt.Sprintf("%s点", strings.Join(hours, "、")))
		} else {
			parts = append(parts, fmt.Sprintf("%s点", hour))
		}
	}

	// 处理日期
	if day != "*" {
		if strings.Contains(day, "-") {
			rangeParts := strings.Split(day, "-")
			if len(rangeParts) == 2 {
				parts = append(parts, fmt.Sprintf("%s号到%s号", rangeParts[0], rangeParts[1]))
			}
		} else if strings.Contains(day, ",") {
			days := strings.Split(day, ",")
			parts = append(parts, fmt.Sprintf("%s号", strings.Join(days, "、")))
		} else {
			parts = append(parts, fmt.Sprintf("%s号", day))
		}
	}

	// 处理月份
	if month != "*" {
		monthNames := map[string]string{
			"1": "1月", "2": "2月", "3": "3月", "4": "4月",
			"5": "5月", "6": "6月", "7": "7月", "8": "8月",
			"9": "9月", "10": "10月", "11": "11月", "12": "12月",
		}
		if strings.Contains(month, ",") {
			months := strings.Split(month, ",")
			var monthDescs []string
			for _, m := range months {
				if desc, ok := monthNames[strings.TrimSpace(m)]; ok {
					monthDescs = append(monthDescs, desc)
				}
			}
			parts = append(parts, strings.Join(monthDescs, "、"))
		} else if desc, ok := monthNames[month]; ok {
			parts = append(parts, desc)
		}
	}

	// 处理星期
	if weekday != "*" {
		weekNames := map[string]string{
			"0": "星期日", "1": "星期一", "2": "星期二", "3": "星期三",
			"4": "星期四", "5": "星期五", "6": "星期六",
		}
		if strings.Contains(weekday, "-") {
			rangeParts := strings.Split(weekday, "-")
			if len(rangeParts) == 2 {
				start, ok1 := weekNames[rangeParts[0]]
				end, ok2 := weekNames[rangeParts[1]]
				if ok1 && ok2 {
					if rangeParts[0] == "1" && rangeParts[1] == "5" {
						parts = append(parts, "工作日")
					} else {
						parts = append(parts, fmt.Sprintf("%s到%s", start, end))
					}
				}
			}
		} else if strings.Contains(weekday, ",") {
			weeks := strings.Split(weekday, ",")
			var weekDescs []string
			for _, w := range weeks {
				if desc, ok := weekNames[strings.TrimSpace(w)]; ok {
					weekDescs = append(weekDescs, desc)
				}
			}
			parts = append(parts, strings.Join(weekDescs, "、"))
		} else if desc, ok := weekNames[weekday]; ok {
			parts = append(parts, desc)
		}
	}

	if len(parts) == 0 {
		return "每分钟执行", nil
	}

	return strings.Join(parts, " "), nil
}
