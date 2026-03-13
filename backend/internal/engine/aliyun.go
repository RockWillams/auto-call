package engine

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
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

// AliyunEngine 阿里云实现
type AliyunEngine struct {
	config *config.AliyunConfig
	logger *zap.Logger
	client *http.Client
	wsDialer *websocket.Dialer
}

// NewAliyunEngine 创建阿里云引擎实例
func NewAliyunEngine(cfg *config.AliyunConfig, logger *zap.Logger) *AliyunEngine {
	return &AliyunEngine{
		config: cfg,
		logger: logger,
		client: &http.Client{Timeout: 30 * time.Second},
		wsDialer: websocket.DefaultDialer,
	}
}

// Name 引擎名称
func (e *AliyunEngine) Name() string {
	return "aliyun"
}

// ASR 语音识别 - 实时流式
func (e *AliyunEngine) ASR(ctx context.Context, audioStream io.Reader) (<-chan ASRResult, error) {
	resultChan := make(chan ASRResult, 100)
	
	// 阿里云实时语音识别 WebSocket 地址
	wsURL := fmt.Sprintf("wss://nls-gateway.cn-shanghai.aliyuncs.com/ws/v1/asr?appkey=%s&token=%s",
		e.config.ASRAppKey, e.getToken())
	
	conn, _, err := e.wsDialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("ASR WebSocket 连接失败: %w", err)
	}
	
	go func() {
		defer close(resultChan)
		defer conn.Close()
		
		// 发送开始指令
		startMsg := map[string]interface{}{
			"header": map[string]interface{}{
				"message_id":    "start",
				"namespace":     "SpeechRecognizer",
				"name":          "StartRecognition",
				"appkey":        e.config.ASRAppKey,
			},
			"payload": map[string]interface{}{
				"format":        "pcm",
				"sample_rate":   16000,
				"enable_intermediate_result": true,
				"enable_punctuation_prediction": true,
			},
		}
		conn.WriteJSON(startMsg)
		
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
						// 发送结束指令
						endMsg := map[string]interface{}{
							"header": map[string]interface{}{
								"message_id": "end",
								"namespace":  "SpeechRecognizer",
								"name":       "StopRecognition",
							},
						}
						conn.WriteJSON(endMsg)
						return
					}
					
					// 发送音频帧
					audioMsg := map[string]interface{}{
						"header": map[string]interface{}{
							"message_id": "audio",
							"namespace":  "SpeechRecognizer",
							"name":       "Recognition",
						},
						"payload": map[string]interface{}{
							"audio": base64.StdEncoding.EncodeToString(buf[:n]),
						},
					}
					conn.WriteJSON(audioMsg)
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
					Header struct {
						Name    string `json:"name"`
						Status  int    `json:"status"`
					} `json:"header"`
					Payload struct {
						Result string  `json:"result"`
						Index  int     `json:"index"`
						Status int     `json:"status"`
					} `json:"payload"`
				}
				if err := json.Unmarshal(msg, &result); err != nil {
					continue
				}
				
				if result.Header.Name == "RecognitionResultChanged" || 
				   result.Header.Name == "SentenceEnd" {
					resultChan <- ASRResult{
						Text:      result.Payload.Result,
						IsFinal:   result.Header.Name == "SentenceEnd",
						Confidence: 0.9,
					}
				}
			}
		}
	}()
	
	return resultChan, nil
}

// TTS 语音合成 - 流式
func (e *AliyunEngine) TTS(ctx context.Context, text string) (<-chan []byte, error) {
	audioChan := make(chan []byte, 100)
	
	// 阿里云语音合成 WebSocket 地址
	wsURL := fmt.Sprintf("wss://nls-gateway.cn-shanghai.aliyuncs.com/ws/v1/tts?appkey=%s&token=%s",
		e.config.TTSAppKey, e.getToken())
	
	conn, _, err := e.wsDialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("TTS WebSocket 连接失败: %w", err)
	}
	
	go func() {
		defer close(audioChan)
		defer conn.Close()
		
		// 发送合成请求
		req := map[string]interface{}{
			"header": map[string]interface{}{
				"message_id": "start",
				"namespace":  "SpeechSynthesizer",
				"name":       "StartSynthesis",
				"appkey":     e.config.TTSAppKey,
			},
			"payload": map[string]interface{}{
				"text":       text,
				"voice":      e.config.TTSVoice,
				"format":     "wav",
				"sample_rate": 16000,
				"volume":     50,
				"speech_rate": 0,
			},
		}
		conn.WriteJSON(req)
		
		// 接收音频数据
		for {
			select {
			case <-ctx.Done():
				return
			default:
				messageType, msg, err := conn.ReadMessage()
				if err != nil {
					return
				}
				
				if messageType == websocket.BinaryMessage {
					// 二进制消息是音频数据
					audioChan <- msg
				} else {
					// 文本消息是控制消息
					var result struct {
						Header struct {
							Name   string `json:"name"`
							Status int    `json:"status"`
						} `json:"header"`
						Payload struct {
							Audio string `json:"audio"`
						} `json:"payload"`
					}
					if err := json.Unmarshal(msg, &result); err != nil {
						continue
					}
					
					if result.Header.Name == "SynthesisCompleted" {
						return
					}
				}
			}
		}
	}()
	
	return audioChan, nil
}

// Chat 对话生成 - 使用通义千问
func (e *AliyunEngine) Chat(ctx context.Context, req *ChatRequest) (*ChatResponse, error) {
	// 通义千问 API (OpenAI 兼容格式)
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
	httpReq.Header.Set("Authorization", "Bearer "+e.getToken())
	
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

// MakeCall 发起外呼 - 阿里云云呼叫中心
func (e *AliyunEngine) MakeCall(ctx context.Context, req *CallRequest) (*CallResponse, error) {
	// 阿里云云呼叫中心外呼 API
	apiURL := fmt.Sprintf("https://ccc.cn-shanghai.aliyuncs.com/?Action=StartCall")
	
	// 构建请求参数
	params := map[string]string{
		"InstanceId":    e.config.CallInstanceID,
		"Caller":        e.config.CallNumber,
		"Callee":        req.Phone,
		"StrategyId":    req.ScriptID,
		"CallbackUrl":   req.CallbackURL,
	}
	
	// 签名
	signedParams := e.signParams(params)
	
	httpReq, err := http.NewRequestWithContext(ctx, "GET", apiURL+"&"+signedParams, nil)
	if err != nil {
		return nil, err
	}
	
	resp, err := e.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("外呼请求失败: %w", err)
	}
	defer resp.Body.Close()
	
	var apiResp struct {
		Code    string `json:"Code"`
		Message string `json:"Message"`
		Data    struct {
			CallID string `json:"CallId"`
		} `json:"Data"`
	}
	
	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return nil, err
	}
	
	if apiResp.Code != "OK" {
		return nil, fmt.Errorf("外呼失败: %s", apiResp.Message)
	}
	
	return &CallResponse{
		CallID:    apiResp.Data.CallID,
		Status:    "ringing",
		StartTime: time.Now(),
	}, nil
}

// GetCallStatus 获取通话状态
func (e *AliyunEngine) GetCallStatus(ctx context.Context, callID string) (*CallStatus, error) {
	apiURL := fmt.Sprintf("https://ccc.cn-shanghai.aliyuncs.com/?Action=GetCallDetail")
	
	params := map[string]string{
		"InstanceId": e.config.CallInstanceID,
		"CallId":     callID,
	}
	
	signedParams := e.signParams(params)
	
	httpReq, err := http.NewRequestWithContext(ctx, "GET", apiURL+"&"+signedParams, nil)
	if err != nil {
		return nil, err
	}
	
	resp, err := e.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("查询状态失败: %w", err)
	}
	defer resp.Body.Close()
	
	var apiResp struct {
		Data struct {
			Status     string `json:"Status"`
			Duration   int    `json:"Duration"`
			RecordUrl  string `json:"RecordUrl"`
			EndReason  string `json:"EndReason"`
		} `json:"Data"`
	}
	
	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return nil, err
	}
	
	return &CallStatus{
		CallID:    callID,
		Status:    apiResp.Data.Status,
		Duration:  apiResp.Data.Duration,
		RecordURL: apiResp.Data.RecordUrl,
		EndReason: apiResp.Data.EndReason,
	}, nil
}

// Hangup 挂断电话
func (e *AliyunEngine) Hangup(ctx context.Context, callID string) error {
	apiURL := fmt.Sprintf("https://ccc.cn-shanghai.aliyuncs.com/?Action=HangupCall")
	
	params := map[string]string{
		"InstanceId": e.config.CallInstanceID,
		"CallId":     callID,
	}
	
	signedParams := e.signParams(params)
	
	httpReq, err := http.NewRequestWithContext(ctx, "POST", apiURL+"&"+signedParams, nil)
	if err != nil {
		return err
	}
	
	resp, err := e.client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("挂断失败: %w", err)
	}
	defer resp.Body.Close()
	
	return nil
}

// VoiceDialog 语音对话 - 集成 ASR + Chat + TTS
func (e *AliyunEngine) VoiceDialog(ctx context.Context, req *VoiceDialogRequest) (<-chan VoiceDialogEvent, error) {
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
				time.Sleep(100 * time.Millisecond)
			}
		}
	}()
	
	return eventChan, nil
}

// getToken 获取访问令牌 (简化版，实际应从 STS 获取)
func (e *AliyunEngine) getToken() string {
	// 实际实现中应调用阿里云 STS 服务获取临时 Token
	// 这里简化处理
	return ""
}

// signParams 对请求参数进行签名
func (e *AliyunEngine) signParams(params map[string]string) string {
	// 添加公共参数
	params["Format"] = "JSON"
	params["Version"] = "2020-07-01"
	params["AccessKeyId"] = e.config.AccessKeyID
	params["SignatureMethod"] = "HMAC-SHA1"
	params["Timestamp"] = time.Now().UTC().Format("2006-01-02T15:04:05Z")
	params["SignatureVersion"] = "1.0"
	params["SignatureNonce"] = fmt.Sprintf("%d", time.Now().UnixNano())
	
	// 构造签名字符串
	var keys []string
	for k := range params {
		keys = append(keys, k)
	}
	
	// URL 编码
	var queryParts []string
	for _, k := range keys {
		queryParts = append(queryParts, 
			url.QueryEscape(k)+"="+url.QueryEscape(params[k]))
	}
	queryString := strings.Join(queryParts, "&")
	
	// 签名
	stringToSign := "GET&%2F&" + url.QueryEscape(queryString)
	h := hmac.New(sha1.New, []byte(e.config.AccessKeySecret+"&"))
	h.Write([]byte(stringToSign))
	signature := base64.StdEncoding.EncodeToString(h.Sum(nil))
	
	return queryString + "&Signature=" + url.QueryEscape(signature)
}

// 确保 AliyunEngine 实现了 Engine 接口
var _ Engine = (*AliyunEngine)(nil)