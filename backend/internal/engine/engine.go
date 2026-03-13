package engine

import (
	"context"
	"io"
	"time"
)

// Engine 引擎接口 - 统一的语音对话引擎
type Engine interface {
	// 引擎信息
	Name() string
	
	// 语音识别 - 实时流式
	ASR(ctx context.Context, audioStream io.Reader) (<-chan ASRResult, error)
	
	// 语音合成 - 流式
	TTS(ctx context.Context, text string) (<-chan []byte, error)
	
	// 对话生成
	Chat(ctx context.Context, req *ChatRequest) (*ChatResponse, error)
	
	// 发起外呼
	MakeCall(ctx context.Context, req *CallRequest) (*CallResponse, error)
	
	// 获取通话状态
	GetCallStatus(ctx context.Context, callID string) (*CallStatus, error)
	
	// 挂断电话
	Hangup(ctx context.Context, callID string) error
	
	// WebSocket 语音对话 (集成 ASR + Chat + TTS)
	VoiceDialog(ctx context.Context, req *VoiceDialogRequest) (<-chan VoiceDialogEvent, error)
}

// ASRResult 语音识别结果
type ASRResult struct {
	Text      string  // 识别文本
	IsFinal   bool    // 是否最终结果
	Confidence float64 // 置信度
}

// ChatRequest 对话请求
type ChatRequest struct {
	SessionID string          // 会话ID
	Message   string          // 用户消息
	History   []Message       // 对话历史
	System    string          // 系统提示词
	Script    *ScriptContext  // 话术上下文
}

// Message 对话消息
type Message struct {
	Role    string // system | user | assistant
	Content string
}

// ScriptContext 话术上下文
type ScriptContext struct {
	ScriptID    string            // 话术ID
	CurrentNode string            // 当前节点
	Variables   map[string]string // 变量
	Products    []Product         // 产品信息
}

// Product 产品信息
type Product struct {
	Name        string
	Description string
	Price       string
	Features    []string
}

// ChatResponse 对话响应
type ChatResponse struct {
	Message    string  // 回复内容
	Action     string  // 下一步动作
	Confidence float64 // 置信度
	Finished   bool    // 是否结束对话
}

// CallRequest 外呼请求
type CallRequest struct {
	CallID      string            // 呼叫ID (可选，不填自动生成)
	Phone       string            // 客户电话
	CallerID    string            // 外呼号码
	ScriptID    string            // 话术ID
	CustomerID  string            // 客户ID
	Variables   map[string]string // 话术变量
	CallbackURL string            // 状态回调URL
}

// CallResponse 外呼响应
type CallResponse struct {
	CallID    string    // 呼叫ID
	Status    string    // 状态
	StartTime time.Time // 开始时间
}

// CallStatus 通话状态
type CallStatus struct {
	CallID       string        // 呼叫ID
	Status       string        // 状态: ringing, answered, ended
	Duration     int           // 通话时长(秒)
	RecordURL    string        // 录音URL
	Transcript   string        // 转写文本
	EndReason    string        // 结束原因
	Events       []CallEvent   // 通话事件
}

// CallEvent 通话事件
type CallEvent struct {
	Time    time.Time
	Type    string // asr, tts, dtmf, hangup
	Content string
}

// VoiceDialogRequest 语音对话请求
type VoiceDialogRequest struct {
	CallID     string          // 呼叫ID
	Script     *ScriptContext  // 话术上下文
	Customer   *CustomerInfo   // 客户信息
	WelcomeMsg string          // 开场白
}

// VoiceDialogEvent 语音对话事件
type VoiceDialogEvent struct {
	Type    string      // asr, chat, tts, action
	Content string      // 内容
	Audio   []byte      // 音频数据(tts时)
	Data    interface{} // 附加数据
}

// CustomerInfo 客户信息
type CustomerInfo struct {
	ID     string
	Name   string
	Phone  string
	Labels map[string]string
}