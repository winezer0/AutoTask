package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"autotask/embeds"
)

// LoadConfig 从YAML文件加载配置，如果文件不存在则自动创建
func LoadConfig(configPath string) (*Config, error) {
	// 检查文件是否存在，如果不存在则创建默认配置
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		if err := createDefaultConfig(configPath); err != nil {
			return nil, fmt.Errorf("创建默认配置文件失败: %v", err)
		}
	}

	// 读取文件内容
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %v", err)
	}

	// 解析YAML
	var config Config
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("解析配置文件失败: %v", err)
	}

	// 验证配置
	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("配置验证失败: %v", err)
	}

	return &config, nil
}

// createDefaultConfig 创建默认配置文件
func createDefaultConfig(configPath string) error {
	// 确保目录存在
	dir := filepath.Dir(configPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("创建配置目录失败: %v", err)
	}

	// 写入默认配置
	if err := os.WriteFile(configPath, embeds.DefaultConfig, 0644); err != nil {
		return fmt.Errorf("写入默认配置文件失败: %v", err)
	}

	return nil
}

// SaveConfig 保存配置到YAML文件
func SaveConfig(config *Config, configPath string) error {
	// 确保目录存在
	dir := filepath.Dir(configPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("创建配置目录失败: %v", err)
	}

	// 序列化为YAML
	data, err := yaml.Marshal(config)
	if err != nil {
		return fmt.Errorf("序列化配置失败: %v", err)
	}

	// 写入文件
	if err := os.WriteFile(configPath, data, 0644); err != nil {
		return fmt.Errorf("写入配置文件失败: %v", err)
	}

	return nil
}

// CreateExampleConfig 创建示例配置
func CreateExampleConfig() *Config {
	return &Config{
		Tasks: []TaskConfig{
			{
				TaskName:  "示例任务1",
				RunCmd:    "notepad.exe",
				StartTime: "*/1 * * * *", // 每1分钟执行一次
				RunTime:   "5s",          // 运行5秒后自动停止
				EndTime:   "",            // 不设置end_time表示不自动停止
				LogNeed:   true,
			},
			{
				TaskName:  "示例任务2",
				RunCmd:    "ping google.com",
				StartTime: "0 */2 * * *",  // 每2小时执行一次
				EndTime:   "30 */2 * * *", // 每2小时的30分钟停止
				RunTime:   "",             // 不设置运行时长
				LogNeed:   false,
			},
		},
	}
}
