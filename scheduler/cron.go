package scheduler

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CronExpression 表示一个cron表达式
type CronExpression struct {
	second  int
	minute  int
	hour    int
	day     int
	month   int
	weekday int

	// 支持通配符和间隔
	secondPattern  string
	minutePattern  string
	hourPattern    string
	dayPattern     string
	monthPattern   string
	weekdayPattern string

	// 标识是否为6字段格式（包含秒）
	hasSeconds bool
}

// ParseCron 解析cron表达式，支持5字段和6字段格式
func ParseCron(cronExpr string) (*CronExpression, error) {
	fields := strings.Fields(cronExpr)

	var expr *CronExpression

	if len(fields) == 5 {
		// 5字段格式：分钟 小时 日 月 星期
		expr = &CronExpression{
			hasSeconds:     false,
			secondPattern:  "0", // 默认为0秒
			minutePattern:  fields[0],
			hourPattern:    fields[1],
			dayPattern:     fields[2],
			monthPattern:   fields[3],
			weekdayPattern: fields[4],
		}
	} else if len(fields) == 6 {
		// 6字段格式：秒 分钟 小时 日 月 星期
		expr = &CronExpression{
			hasSeconds:     true,
			secondPattern:  fields[0],
			minutePattern:  fields[1],
			hourPattern:    fields[2],
			dayPattern:     fields[3],
			monthPattern:   fields[4],
			weekdayPattern: fields[5],
		}
	} else {
		return nil, fmt.Errorf("cron表达式必须包含5个或6个字段，当前为%d个字段: %s", len(fields), cronExpr)
	}

	return expr, nil
}

// NextTime 计算下一次执行时间
func (c *CronExpression) NextTime(from time.Time) (time.Time, error) {
	var next time.Time
	var increment time.Duration

	if c.hasSeconds {
		// 6字段格式：从下一秒开始计算
		next = from.Truncate(time.Second).Add(time.Second)
		increment = time.Second
	} else {
		// 5字段格式：从下一分钟开始计算
		next = from.Truncate(time.Minute).Add(time.Minute)
		increment = time.Minute
	}

	// 最多查找一年
	maxTime := from.Add(365 * 24 * time.Hour)

	for next.Before(maxTime) {
		if c.matches(next) {
			return next, nil
		}
		next = next.Add(increment)
	}

	return time.Time{}, fmt.Errorf("在一年内找不到匹配的时间")
}

// matches 检查时间是否匹配cron表达式
func (c *CronExpression) matches(t time.Time) bool {
	secondMatch := c.matchesField(c.secondPattern, t.Second(), 0, 59)
	minuteMatch := c.matchesField(c.minutePattern, t.Minute(), 0, 59)
	hourMatch := c.matchesField(c.hourPattern, t.Hour(), 0, 23)
	dayMatch := c.matchesField(c.dayPattern, t.Day(), 1, 31)
	monthMatch := c.matchesField(c.monthPattern, int(t.Month()), 1, 12)
	weekdayMatch := c.matchesField(c.weekdayPattern, int(t.Weekday()), 0, 6)

	return secondMatch && minuteMatch && hourMatch && dayMatch && monthMatch && weekdayMatch
}

// matchesField 检查单个字段是否匹配
func (c *CronExpression) matchesField(pattern string, value, min, max int) bool {
	// 处理通配符
	if pattern == "*" {
		return true
	}

	// 处理间隔表达式 */n
	if strings.HasPrefix(pattern, "*/") {
		intervalStr := strings.TrimPrefix(pattern, "*/")
		interval, err := strconv.Atoi(intervalStr)
		if err != nil {
			return false
		}
		return value%interval == 0
	}

	// 处理范围表达式 n-m
	if strings.Contains(pattern, "-") {
		parts := strings.Split(pattern, "-")
		if len(parts) == 2 {
			start, err1 := strconv.Atoi(parts[0])
			end, err2 := strconv.Atoi(parts[1])
			if err1 == nil && err2 == nil {
				return value >= start && value <= end
			}
		}
	}

	// 处理列表表达式 n,m,o
	if strings.Contains(pattern, ",") {
		values := strings.Split(pattern, ",")
		for _, v := range values {
			if num, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				if num == value {
					return true
				}
			}
		}
		return false
	}

	// 处理单个数值
	if num, err := strconv.Atoi(pattern); err == nil {
		return num == value
	}

	return false
}

// IsValid 验证cron表达式是否有效
func (c *CronExpression) IsValid() error {
	// 验证各个字段的格式
	if c.hasSeconds {
		if err := c.validateField(c.secondPattern, 0, 59, "秒"); err != nil {
			return err
		}
	}
	if err := c.validateField(c.minutePattern, 0, 59, "分钟"); err != nil {
		return err
	}
	if err := c.validateField(c.hourPattern, 0, 23, "小时"); err != nil {
		return err
	}
	if err := c.validateField(c.dayPattern, 1, 31, "日"); err != nil {
		return err
	}
	if err := c.validateField(c.monthPattern, 1, 12, "月"); err != nil {
		return err
	}
	if err := c.validateField(c.weekdayPattern, 0, 6, "星期"); err != nil {
		return err
	}

	return nil
}

// validateField 验证单个字段
func (c *CronExpression) validateField(pattern string, min, max int, fieldName string) error {
	if pattern == "*" {
		return nil
	}

	// 验证间隔表达式
	if strings.HasPrefix(pattern, "*/") {
		intervalStr := strings.TrimPrefix(pattern, "*/")
		interval, err := strconv.Atoi(intervalStr)
		if err != nil || interval <= 0 {
			return fmt.Errorf("%s字段间隔值无效: %s", fieldName, pattern)
		}
		return nil
	}

	// 验证范围表达式
	if strings.Contains(pattern, "-") {
		parts := strings.Split(pattern, "-")
		if len(parts) != 2 {
			return fmt.Errorf("%s字段范围格式无效: %s", fieldName, pattern)
		}
		start, err1 := strconv.Atoi(parts[0])
		end, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil {
			return fmt.Errorf("%s字段范围值无效: %s", fieldName, pattern)
		}
		if start < min || end > max || start > end {
			return fmt.Errorf("%s字段范围超出有效范围 [%d-%d]: %s", fieldName, min, max, pattern)
		}
		return nil
	}

	// 验证列表表达式
	if strings.Contains(pattern, ",") {
		values := strings.Split(pattern, ",")
		for _, v := range values {
			num, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil {
				return fmt.Errorf("%s字段列表值无效: %s", fieldName, v)
			}
			if num < min || num > max {
				return fmt.Errorf("%s字段值超出有效范围 [%d-%d]: %d", fieldName, min, max, num)
			}
		}
		return nil
	}

	// 验证单个数值
	num, err := strconv.Atoi(pattern)
	if err != nil {
		return fmt.Errorf("%s字段格式无效: %s", fieldName, pattern)
	}
	if num < min || num > max {
		return fmt.Errorf("%s字段值超出有效范围 [%d-%d]: %d", fieldName, min, max, num)
	}

	return nil
}
