package engine

import (
	"context"
	"fmt"
	"io"
	"sync"

	"auto-call/internal/config"
	"go.uber.org/zap"
)

// Router 引擎路由器 - 根据配置选择使用哪家引擎
type Router struct {
	mu       sync.RWMutex
	current  string
	engines  map[string]Engine
	logger   *zap.Logger
}

// NewRouter 创建引擎路由器
func NewRouter(cfg *config.Config, logger *zap.Logger) *Router {
	router := &Router{
		current: cfg.Engine.Default,
		engines: make(map[string]Engine),
		logger:  logger,
	}
	
	// 初始化火山引擎
	if cfg.Volcano.AccessKey != "" {
		router.engines["volcano"] = NewVolcanoEngine(&cfg.Volcano, logger)
		logger.Info("火山引擎已初始化")
	}
	
	// 初始化阿里云引擎
	if cfg.Aliyun.AccessKeyID != "" {
		router.engines["aliyun"] = NewAliyunEngine(&cfg.Aliyun, logger)
		logger.Info("阿里云引擎已初始化")
	}
	
	return router
}

// GetEngine 获取当前引擎
func (r *Router) GetEngine() Engine {
	r.mu.RLock()
	defer r.mu.RUnlock()
	
	if engine, ok := r.engines[r.current]; ok {
		return engine
	}
	
	// 回退到第一个可用引擎
	for _, engine := range r.engines {
		return engine
	}
	
	return nil
}

// GetEngineByName 指定引擎名称获取
func (r *Router) GetEngineByName(name string) Engine {
	r.mu.RLock()
	defer r.mu.RUnlock()
	
	return r.engines[name]
}

// Switch 切换引擎
func (r *Router) Switch(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	
	if _, ok := r.engines[name]; !ok {
		return fmt.Errorf("引擎 %s 不存在", name)
	}
	
	r.current = name
	r.logger.Info("引擎已切换", zap.String("engine", name))
	return nil
}

// Current 获取当前引擎名称
func (r *Router) Current() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.current
}

// Available 获取可用引擎列表
func (r *Router) Available() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	
	var list []string
	for name := range r.engines {
		list = append(list, name)
	}
	return list
}

// === 代理方法 - 调用当前引擎 ===

// ASR 语音识别
func (r *Router) ASR(ctx context.Context, audioStream io.Reader) (<-chan ASRResult, error) {
	return r.GetEngine().ASR(ctx, audioStream)
}

// TTS 语音合成
func (r *Router) TTS(ctx context.Context, text string) (<-chan []byte, error) {
	return r.GetEngine().TTS(ctx, text)
}

// Chat 对话生成
func (r *Router) Chat(ctx context.Context, req *ChatRequest) (*ChatResponse, error) {
	return r.GetEngine().Chat(ctx, req)
}

// MakeCall 发起外呼
func (r *Router) MakeCall(ctx context.Context, req *CallRequest, engineName string) (*CallResponse, error) {
	var engine Engine
	if engineName != "" {
		engine = r.GetEngineByName(engineName)
	}
	if engine == nil {
		engine = r.GetEngine()
	}
	return engine.MakeCall(ctx, req)
}

// GetCallStatus 获取通话状态
func (r *Router) GetCallStatus(ctx context.Context, callID string, engineName string) (*CallStatus, error) {
	var engine Engine
	if engineName != "" {
		engine = r.GetEngineByName(engineName)
	}
	if engine == nil {
		engine = r.GetEngine()
	}
	return engine.GetCallStatus(ctx, callID)
}

// Hangup 挂断电话
func (r *Router) Hangup(ctx context.Context, callID string, engineName string) error {
	var engine Engine
	if engineName != "" {
		engine = r.GetEngineByName(engineName)
	}
	if engine == nil {
		engine = r.GetEngine()
	}
	return engine.Hangup(ctx, callID)
}

// VoiceDialog 语音对话
func (r *Router) VoiceDialog(ctx context.Context, req *VoiceDialogRequest) (<-chan VoiceDialogEvent, error) {
	return r.GetEngine().VoiceDialog(ctx, req)
}