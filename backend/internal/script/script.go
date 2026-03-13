package script

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"
)

// Script 话术模板
type Script struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Product     ProductInfo       `json:"product"`
	Flow        []FlowNode        `json:"flow"`
	Objections  []ObjectionHandler `json:"objections"`
	Greetings   []string          `json:"greetings"`
	Closings    []string          `json:"closings"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
}

// ProductInfo 产品信息
type ProductInfo struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Price       string   `json:"price"`
	Features    []string `json:"features"`
	Benefits    []string `json:"benefits"`
}

// FlowNode 流程节点
type FlowNode struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Type        string            `json:"type"` // greeting, intro, pitch, objection, closing
	Content     string            `json:"content"`
	NextNodes   []string          `json:"next_nodes"`
	Conditions  []Condition       `json:"conditions"`
	Variables   map[string]string `json:"variables"`
}

// Condition 条件
type Condition struct {
	Type    string `json:"type"`    // intent, keyword, sentiment
	Value   string `json:"value"`   // 匹配值
	NextNode string `json:"next_node"` // 命中后跳转节点
}

// ObjectionHandler 异议处理
type ObjectionHandler struct {
	Keyword     string   `json:"keyword"`     // 触发关键词
	Intent      string   `json:"intent"`      // 意图类型
	Responses   []string `json:"responses"`   // 回复话术
	NextAction  string   `json:"next_action"` // 下一步动作
}

// DialogState 对话状态
type DialogState struct {
	ScriptID      string
	CurrentNode   string
	History       []Message
	Variables     map[string]string
	ObjectionCount int
	LoopCount     int
	StartTime     time.Time
	LastActivity  time.Time
}

// Message 对话消息
type Message struct {
	Role      string    `json:"role"`       // user, assistant, system
	Content   string    `json:"content"`
	Timestamp time.Time `json:"timestamp"`
	Intent    string    `json:"intent"`     // 识别的意图
	Sentiment string    `json:"sentiment"`  // 情感
}

// ScriptEngine 话术引擎
type ScriptEngine struct {
	mu      sync.RWMutex
	scripts map[string]*Script
	states  map[string]*DialogState // callID -> state
	logger  *zap.Logger
}

// NewScriptEngine 创建话术引擎
func NewScriptEngine(logger *zap.Logger) *ScriptEngine {
	return &ScriptEngine{
		scripts: make(map[string]*Script),
		states:  make(map[string]*DialogState),
		logger:  logger,
	}
}

// LoadScript 加载话术
func (e *ScriptEngine) LoadScript(script *Script) {
	e.mu.Lock()
	defer e.mu.Unlock()
	
	script.UpdatedAt = time.Now()
	if script.CreatedAt.IsZero() {
		script.CreatedAt = time.Now()
	}
	
	e.scripts[script.ID] = script
	e.logger.Info("话术已加载", 
		zap.String("id", script.ID),
		zap.String("name", script.Name))
}

// GetScript 获取话术
func (e *ScriptEngine) GetScript(id string) *Script {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.scripts[id]
}

// ListScripts 列出所有话术
func (e *ScriptEngine) ListScripts() []*Script {
	e.mu.RLock()
	defer e.mu.RUnlock()
	
	var list []*Script
	for _, s := range e.scripts {
		list = append(list, s)
	}
	return list
}

// StartDialog 开始对话
func (e *ScriptEngine) StartDialog(scriptID string) (*DialogState, string) {
	script := e.GetScript(scriptID)
	if script == nil {
		return nil, ""
	}
	
	// 创建对话状态
	state := &DialogState{
		ScriptID:     scriptID,
		CurrentNode:  script.Flow[0].ID,
		History:      make([]Message, 0),
		Variables:    make(map[string]string),
		StartTime:    time.Now(),
		LastActivity: time.Now(),
	}
	
	// 生成唯一状态ID
	stateID := fmt.Sprintf("state_%d", time.Now().UnixNano())
	e.mu.Lock()
	e.states[stateID] = state
	e.mu.Unlock()
	
	// 获取开场白
	var greeting string
	if len(script.Greetings) > 0 {
		greeting = script.Greetings[0]
	} else if len(script.Flow) > 0 {
		greeting = script.Flow[0].Content
	}
	
	return state, greeting
}

// ProcessInput 处理用户输入
func (e *ScriptEngine) ProcessInput(ctx context.Context, stateID string, userInput string) (string, string, bool) {
	e.mu.Lock()
	state, ok := e.states[stateID]
	if !ok {
		e.mu.Unlock()
		return "", "对话不存在", false
	}
	e.mu.Unlock()
	
	script := e.GetScript(state.ScriptID)
	if script == nil {
		return "", "话术不存在", false
	}
	
	// 记录用户消息
	state.History = append(state.History, Message{
		Role:      "user",
		Content:   userInput,
		Timestamp: time.Now(),
	})
	state.LastActivity = time.Now()
	
	// 1. 检查是否需要转人工
	if e.needHumanTransfer(userInput, state) {
		return "正在为您转接人工客服，请稍等...", "transfer", true
	}
	
	// 2. 检查异议处理
	response, handled := e.handleObjection(script, state, userInput)
	if handled {
		state.History = append(state.History, Message{
			Role:      "assistant",
			Content:   response,
			Timestamp: time.Now(),
		})
		return response, "continue", false
	}
	
	// 3. 正常流程推进
	response, nextNode := e.advanceFlow(script, state, userInput)
	
	state.CurrentNode = nextNode
	state.History = append(state.History, Message{
		Role:      "assistant",
		Content:   response,
		Timestamp: time.Now(),
	})
	
	// 检查是否结束
	finished := nextNode == "" || nextNode == "end"
	
	return response, "continue", finished
}

// handleObjection 处理异议
func (e *ScriptEngine) handleObjection(script *Script, state *DialogState, input string) (string, bool) {
	for _, handler := range script.Objections {
		// 简单关键词匹配
		if containsKeyword(input, handler.Keyword) {
			state.ObjectionCount++
			
			// 选择一个回复
			if len(handler.Responses) > 0 {
				idx := state.ObjectionCount % len(handler.Responses)
				return handler.Responses[idx], true
			}
		}
	}
	return "", false
}

// advanceFlow 推进流程
func (e *ScriptEngine) advanceFlow(script *Script, state *DialogState, input string) (string, string) {
	// 查找当前节点
	var currentNode *FlowNode
	for i, node := range script.Flow {
		if node.ID == state.CurrentNode {
			currentNode = &script.Flow[i]
			break
		}
	}
	
	if currentNode == nil {
		return "", ""
	}
	
	// 检查条件
	for _, cond := range currentNode.Conditions {
		if matchesCondition(input, cond) {
			return getNextContent(script, cond.NextNode), cond.NextNode
		}
	}
	
	// 默认推进到下一个节点
	if len(currentNode.NextNodes) > 0 {
		nextID := currentNode.NextNodes[0]
		return getNextContent(script, nextID), nextID
	}
	
	return "", ""
}

// needHumanTransfer 判断是否需要转人工
func (e *ScriptEngine) needHumanTransfer(input string, state *DialogState) bool {
	// 关键词检测
	transferKeywords := []string{"转人工", "人工客服", "投诉", "骂"}
	for _, kw := range transferKeywords {
		if containsKeyword(input, kw) {
			return true
		}
	}
	
	// 异议次数过多
	if state.ObjectionCount >= 3 {
		return true
	}
	
	return false
}

// GetState 获取对话状态
func (e *ScriptEngine) GetState(stateID string) *DialogState {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.states[stateID]
}

// EndDialog 结束对话
func (e *ScriptEngine) EndDialog(stateID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.states, stateID)
}

// ExportScript 导出话术为 JSON
func (e *ScriptEngine) ExportScript(id string) ([]byte, error) {
	script := e.GetScript(id)
	if script == nil {
		return nil, fmt.Errorf("话术不存在")
	}
	return json.MarshalIndent(script, "", "  ")
}

// ImportScript 从 JSON 导入话术
func (e *ScriptEngine) ImportScript(data []byte) error {
	var script Script
	if err := json.Unmarshal(data, &script); err != nil {
		return err
	}
	e.LoadScript(&script)
	return nil
}

// === 辅助函数 ===

func containsKeyword(text, keyword string) bool {
	// 简单包含检测，实际可使用更复杂的匹配算法
	return len(text) > 0 && len(keyword) > 0 && 
		(text == keyword || len(text) >= len(keyword) && 
		 findSubstring(text, keyword))
}

func findSubstring(text, sub string) bool {
	for i := 0; i <= len(text)-len(sub); i++ {
		if text[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func matchesCondition(input string, cond Condition) bool {
	switch cond.Type {
	case "keyword":
		return containsKeyword(input, cond.Value)
	case "intent":
		// 实际实现需要 NLU 意图识别
		return false
	default:
		return false
	}
}

func getNextContent(script *Script, nodeID string) string {
	for _, node := range script.Flow {
		if node.ID == nodeID {
			return node.Content
		}
	}
	return ""
}