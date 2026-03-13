package engine

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"auto-call/internal/config"
	"github.com/gorilla/websocket"
	"go.uber.org/zap"
)

// VolcanoEngine 火山引擎实现
type VolcanoEngine struct {
	config *config.VolcanoConfig
	logger *zap.Logger
	client *http.Client
	wsDialer *websocket.Dialer
}

// NewVolcanoEngine 创建火山引擎实例
func NewVolcanoEngine(cfg *config.VolcanoConfig, logger *zap.Logger) *VolcanoEngine {
	return &VolcanoEngine{
		config: cfg,
		logger: logger,
		client: &http.Client{Timeout: 30 * time.Second},
		wsDialer: websocket.DefaultDialer,
	}
}

// Name 引擎名称
func (e *VolcanoEngine) Name() string {
	return "volcano"
}

// ASR 语音识别 - 实时流式
func (e *VolcanoEngine) ASR(ctx context.Context, audioStream io.Reader) (<-chan ASRResult, error) {
	resultChan := make(chan ASRResult, 100)
	
	// 火山引擎 ASR WebSocket 地址
	wsURL := fmt.Sprintf("wss://openspeech.bytedance.com/api/v2/asr?appid=%s&cluster=%s",
		e.config.ASRAppID, e.config.ASRCluster)
	
	// 构建认证
	authStr := e.buildAuth()
	
	// 连接 WebSocket
	header := http.Header{}
	header.Set("Authorization", authStr)
	
	conn, _, err := e.wsDialer.DialContext(ctx, wsURL, header)
	if err != nil {
		return nil, fmt.Errorf("ASR WebSocket 连接失败: %w", err)
	}
	
	go func() {
		defer close(resultChan)
		defer conn.Close()
		
		// 发送音频数据
		go func() {
			buf := make([]byte, 3200) // 100ms @ 16kHz 16bit
			for {
				select {
				case <-ctx.Done():
					return
				default:
					n, err := audioStream.Read(buf)
					if err != nil {
						return
					}
					
					// 发送音频帧
					msg := map[string]interface{}{
						"type": "audio",
						"data": buf[:n],
					}
					conn.WriteJSON(msg)
				}
			}
		}()
		
		// 接收识别结果
		for {
			select {
			case <-ctx.Done():
				return
			default:
				_, msg, err := conn.ReadMessage()
				if err != nil {
					return
				}
				
				var result struct {
					Result string  `json:"result"`
					IsFinal bool   `json:"is_final"`
					Score   float64 `json:"score"`
				}
				if err := json.Unmarshal(msg, &result); err != nil {
					continue
				}
				
				resultChan <- ASRResult{
					Text:      result.Result,
					IsFinal:   result.IsFinal,
					Confidence: result.Score,
				}
			}
		}
	}()
	
	return resultChan, nil
}

// TTS 语音合成 - 流式
func (e *VolcanoEngine) TTS(ctx context.Context, text string) (<-chan []byte, error) {
	audioChan := make(chan []byte, 100)
	
	// 火山引擎 TTS WebSocket 地址
	wsURL := fmt.Sprintf("wss://openspeech.bytedance.com/api/v2/tts?appid=%s&cluster=%s",
		e.config.TTSAppID, e.config.TTSCluster)
	
	authStr := e.buildAuth()
	
	header := http.Header{}
	header.Set("Authorization", authStr)
	
	conn, _, err := e.wsDialer.DialContext(ctx, wsURL, header)
	if err != nil {
		return nil, fmt.Errorf("TTS WebSocket 连接失败: %w", err)
	}
	
	go func() {
		defer close(audioChan)
		defer conn.Close()
		
		// 发送合成请求
		req := map[string]interface{}{
			"type":      "synthesize",
			"text":      text,
			"voice":     e.config.TTSVoice,
			"format":    "wav",
			"sample_rate": 16000,
		}
		conn.WriteJSON(req)
		
		// 接收音频数据
		for {
			select {
			case <-ctx.Done():
				return
			default:
				_, msg, err := conn.ReadMessage()
				if err != nil {
					return
				}
				
				var result struct {
					Type  string `json:"type"`
					Audio []byte `json:"audio"`
					Done  bool   `json:"done"`
				}
				if err := json.Unmarshal(msg, &result); err != nil {
					continue
				}
				
				if result.Type == "audio" && len(result.Audio) > 0 {
					audioChan <- result.Audio
				}
				
				if result.Done {
					return
				}
			}
		}
	}()
	
	return audioChan, nil
}

// Chat 对话生成 - 使用豆包大模型
func (e *VolcanoEngine) Chat(ctx context.Context, req *ChatRequest) (*ChatResponse, error) {
	// 豆包大模型 API (OpenAI 兼容格式)
	messages := make([]map[string]string, 0)
	
	// 添加系统提示词
	if req.System != "" {
		messages = append(messages, map[string]string{
			"role":    "system",
			"content": req.System,
		})
	}
	
	// 添加历史消息
	for _, m := range req.History {
		messages = append(messages, map[string]string{
			"role":    m.Role,
			"content": m.Content,
		})
	}
	
	// 添加当前消息
	messages = append(messages, map[string]string{
		"role":    "user",
		"content": req.Message,
	})
	
	// 构建请求
	apiReq := map[string]interface{}{
		"model":    e.config.LLMModel,
		"messages": messages,
		"stream":   false,
	}
	
	body, _ := json.Marshal(apiReq)
	
	httpReq, err := http.NewRequestWithContext(ctx, "POST", e.config.LLMEndpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", e.buildAuth())
	
	resp, err := e.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("LLM 请求失败: %w", err)
	}
	defer resp.Body.Close()
	
	var apiResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	
	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return nil, err
	}
	
	if len(apiResp.Choices) == 0 {
		return nil, fmt.Errorf("LLM 无响应")
	}
	
	return &ChatResponse{
		Message:    apiResp.Choices[0].Message.Content,
		Confidence: 0.9,
		Finished:   false,
	}, nil
}

// MakeCall 发起外呼
func (e *VolcanoEngine) MakeCall(ctx context.Context, req *CallRequest) (*CallResponse, error) {
	// 火山引擎云通信外呼 API
	apiURL := fmt.Sprintf("https://cloudcommunication.volcengineapi.com/api/v1/call/outbound")
	
	apiReq := map[string]interface{}{
		"app_id":       e.config.CallAppID,
		"caller":       e.config.CallNumber,
		"callee":       req.Phone,
		"template_id":  req.ScriptID,
		"variables":    req.Variables,
		"callback_url": req.CallbackURL,
	}
	
	body, _ := json.Marshal(apiReq)
	
	httpReq, err := http.NewRequestWithContext(ctx, "POST", apiURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", e.buildAuth())
	
	resp, err := e.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("外呼请求失败: %w", err)
	}
	defer resp.Body.Close()
	
	var apiResp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			CallID string `json:"call_id"`
			Status string `json:"status"`
		} `json:"data"`
	}
	
	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return nil, err
	}
	
	if apiResp.Code != 0 {
		return nil, fmt.Errorf("外呼失败: %s", apiResp.Message)
	}
	
	return &CallResponse{
		CallID:    apiResp.Data.CallID,
		Status:    apiResp.Data.Status,
		StartTime: time.Now(),
	}, nil
}

// GetCallStatus 获取通话状态
func (e *VolcanoEngine) GetCallStatus(ctx context.Context, callID string) (*CallStatus, error) {
	apiURL := fmt.Sprintf("https://cloudcommunication.volcengineapi.com/api/v1/call/status?call_id=%s", callID)
	
	httpReq, err := http.NewRequestWithContext(ctx, "GET", apiURL, nil)
	if err != nil {
		return nil, err
	}
	
	httpReq.Header.Set("Authorization", e.buildAuth())
	
	resp, err := e.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("查询状态失败: %w", err)
	}
	defer resp.Body.Close()
	
	var apiResp struct {
		Data struct {
			CallID     string `json:"call_id"`
			Status     string `json:"status"`
			Duration   int    `json:"duration"`
			RecordURL  string `json:"record_url"`
			Transcript string `json:"transcript"`
			EndReason  string `json:"end_reason"`
		} `json:"data"`
	}
	
	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return nil, err
	}
	
	return &CallStatus{
		CallID:     apiResp.Data.CallID,
		Status:     apiResp.Data.Status,
		Duration:   apiResp.Data.Duration,
		RecordURL:  apiResp.Data.RecordURL,
		Transcript: apiResp.Data.Transcript,
		EndReason:  apiResp.Data.EndReason,
	}, nil
}

// Hangup 挂断电话
func (e *VolcanoEngine) Hangup(ctx context.Context, callID string) error {
	apiURL := "https://cloudcommunication.volcengineapi.com/api/v1/call/hangup"
	
	apiReq := map[string]interface{}{
		"call_id": callID,
	}
	
	body, _ := json.Marshal(apiReq)
	
	httpReq, err := http.NewRequestWithContext(ctx, "POST", apiURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", e.buildAuth())
	
	resp, err := e.client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("挂断失败: %w", err)
	}
	defer resp.Body.Close()
	
	return nil
}

// VoiceDialog 语音对话 - 集成 ASR + Chat + TTS
func (e *VolcanoEngine) VoiceDialog(ctx context.Context, req *VoiceDialogRequest) (<-chan VoiceDialogEvent, error) {
	eventChan := make(chan VoiceDialogEvent, 100)
	
	go func() {
		defer close(eventChan)
		
		// 1. 播放开场白
		if req.WelcomeMsg != "" {
			audioChan, err := e.TTS(ctx, req.WelcomeMsg)
			if err == nil {
				for audio := range audioChan {
					eventChan <- VoiceDialogEvent{
						Type:  "tts",
						Audio: audio,
					}
				}
			}
		}
		
		// 2. 进入对话循环
		history := make([]Message, 0)
		for {
			select {
			case <-ctx.Done():
				return
			default:
				// 等待用户说话 (这里需要实际的音频输入)
				// 实际实现中需要通过 WebSocket 接收音频流
				time.Sleep(100 * time.Millisecond)
			}
		}
	}()
	
	return eventChan, nil
}

// buildAuth 构建认证字符串
func (e *VolcanoEngine) buildAuth() string {
	now := time.Now().Unix()
	stringToSign := fmt.Sprintf("%d\n%s", now, e.config.AccessKey)
	
	h := hmac.New(sha256.New, []byte(e.config.SecretKey))
	h.Write([]byte(stringToSign))
	signature := hex.EncodeToString(h.Sum(nil))
	
	return fmt.Sprintf("HMAC-SHA256 Credential=%s, SignedHeaders=, Signature=%s",
		e.config.AccessKey, signature)
}

// URLDecode URL 解码
func URLDecode(s string) string {
	decoded, _ := url.QueryUnescape(s)
	return decoded
}

// 确保 VolcanoEngine 实现了 Engine 接口
var _ Engine = (*VolcanoEngine)(nil)

// 辅助函数
func containsLowerCase(s, substr string) bool {
	return strings.Contains(strings.ToLower(s), substr)
}