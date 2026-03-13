package config

import (
	"fmt"
	"github.com/spf13/viper"
)

// Config 全局配置
type Config struct {
	Server   ServerConfig   `mapstructure:"server"`
	Database DatabaseConfig `mapstructure:"database"`
	Engine   EngineConfig   `mapstructure:"engine"`
	Volcano  VolcanoConfig  `mapstructure:"volcano"`
	Aliyun   AliyunConfig   `mapstructure:"aliyun"`
}

// ServerConfig 服务器配置
type ServerConfig struct {
	Port int    `mapstructure:"port"`
	Mode string `mapstructure:"mode"`
}

// DatabaseConfig 数据库配置
type DatabaseConfig struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	User     string `mapstructure:"user"`
	Password string `mapstructure:"password"`
	Database string `mapstructure:"database"`
}

// EngineConfig 引擎配置
type EngineConfig struct {
	Default string `mapstructure:"default"` // volcano | aliyun
}

// VolcanoConfig 火山引擎配置
type VolcanoConfig struct {
	AccessKey    string `mapstructure:"access_key"`
	SecretKey    string `mapstructure:"secret_key"`
	Region       string `mapstructure:"region"`
	
	// ASR 配置
	ASRAppID     string `mapstructure:"asr_app_id"`
	ASRCluster   string `mapstructure:"asr_cluster"`
	
	// TTS 配置
	TTSAppID     string `mapstructure:"tts_app_id"`
	TTSCluster   string `mapstructure:"tts_cluster"`
	TTSVoice     string `mapstructure:"tts_voice"`
	
	// LLM 配置 (豆包大模型)
	LLMEndpoint  string `mapstructure:"llm_endpoint"`
	LLMModel     string `mapstructure:"llm_model"`
	
	// 外呼配置
	CallAppID    string `mapstructure:"call_app_id"`
	CallNumber   string `mapstructure:"call_number"` // 外呼号码
}

// AliyunConfig 阿里云配置
type AliyunConfig struct {
	AccessKeyID     string `mapstructure:"access_key_id"`
	AccessKeySecret string `mapstructure:"access_key_secret"`
	Region          string `mapstructure:"region"`
	
	// ASR 配置
	ASRAppKey       string `mapstructure:"asr_app_key"`
	
	// TTS 配置
	TTSAppKey       string `mapstructure:"tts_app_key"`
	TTSVoice        string `mapstructure:"tts_voice"`
	
	// LLM 配置 (通义千问)
	LLMEndpoint     string `mapstructure:"llm_endpoint"`
	LLMModel        string `mapstructure:"llm_model"`
	
	// 外呼配置
	CallInstanceID  string `mapstructure:"call_instance_id"`
	CallNumber      string `mapstructure:"call_number"`
}

// Load 加载配置
func Load(configPath string) (*Config, error) {
	v := viper.New()
	v.SetConfigFile(configPath)
	v.SetConfigType("yaml")
	
	// 设置默认值
	v.SetDefault("server.port", 8080)
	v.SetDefault("server.mode", "debug")
	v.SetDefault("engine.default", "volcano")
	
	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}
	
	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("解析配置失败: %w", err)
	}
	
	return &cfg, nil
}

// DSN 返回数据库连接字符串
func (c *DatabaseConfig) DSN() string {
	return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?charset=utf8mb4&parseTime=True&loc=Local",
		c.User, c.Password, c.Host, c.Port, c.Database)
}