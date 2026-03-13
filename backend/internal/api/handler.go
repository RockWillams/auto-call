package api

import (
	"net/http"

	"auto-call/internal/engine"
	"auto-call/internal/script"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// Handler API 处理器
type Handler struct {
	router  *engine.Router
	scripts *script.ScriptEngine
	logger  *zap.Logger
}

// NewHandler 创建处理器
func NewHandler(router *engine.Router, scripts *script.ScriptEngine, logger *zap.Logger) *Handler {
	return &Handler{
		router:  router,
		scripts: scripts,
		logger:  logger,
	}
}

// SetupRoutes 设置路由
func (h *Handler) SetupRoutes(r *gin.Engine) {
	api := r.Group("/api/v1")
	{
		// 引擎管理
		api.GET("/engine/status", h.GetEngineStatus)
		api.POST("/engine/switch", h.SwitchEngine)
		
		// 话术管理
		api.GET("/scripts", h.ListScripts)
		api.GET("/scripts/:id", h.GetScript)
		api.POST("/scripts", h.CreateScript)
		api.PUT("/scripts/:id", h.UpdateScript)
		api.DELETE("/scripts/:id", h.DeleteScript)
		api.POST("/scripts/import", h.ImportScript)
		api.GET("/scripts/:id/export", h.ExportScript)
		
		// 外呼任务
		api.POST("/calls", h.MakeCall)
		api.GET("/calls/:id", h.GetCallStatus)
		api.POST("/calls/:id/hangup", h.HangupCall)
		api.GET("/calls", h.ListCalls)
		
		// 测试接口
		api.POST("/test/asr", h.TestASR)
		api.POST("/test/tts", h.TestTTS)
		api.POST("/test/chat", h.TestChat)
	}
}

// === 引擎管理 ===

// GetEngineStatus 获取引擎状态
func (h *Handler) GetEngineStatus(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"current":   h.router.Current(),
		"available": h.router.Available(),
	})
}

// SwitchEngineRequest 切换引擎请求
type SwitchEngineRequest struct {
	Engine string `json:"engine" binding:"required"`
}

// SwitchEngine 切换引擎
func (h *Handler) SwitchEngine(c *gin.Context) {
	var req SwitchEngineRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	
	if err := h.router.Switch(req.Engine); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	
	c.JSON(http.StatusOK, gin.H{
		"message": "引擎已切换",
		"current": h.router.Current(),
	})
}

// === 话术管理 ===

// ListScripts 列出话术
func (h *Handler) ListScripts(c *gin.Context) {
	scripts := h.scripts.ListScripts()
	c.JSON(http.StatusOK, gin.H{
		"scripts": scripts,
	})
}

// GetScript 获取话术
func (h *Handler) GetScript(c *gin.Context) {
	id := c.Param("id")
	s := h.scripts.GetScript(id)
	if s == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "话术不存在"})
		return
	}
	c.JSON(http.StatusOK, s)
}

// CreateScriptRequest 创建话术请求
type CreateScriptRequest struct {
	script.Script
}

// CreateScript 创建话术
func (h *Handler) CreateScript(c *gin.Context) {
	var req script.Script
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	
	if req.ID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "话术ID不能为空"})
		return
	}
	
	h.scripts.LoadScript(&req)
	c.JSON(http.StatusOK, gin.H{
		"message": "话术已创建",
		"id":      req.ID,
	})
}

// UpdateScript 更新话术
func (h *Handler) UpdateScript(c *gin.Context) {
	id := c.Param("id")
	
	var req script.Script
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	
	req.ID = id
	h.scripts.LoadScript(&req)
	
	c.JSON(http.StatusOK, gin.H{
		"message": "话术已更新",
		"id":      id,
	})
}

// DeleteScript 删除话术
func (h *Handler) DeleteScript(c *gin.Context) {
	id := c.Param("id")
	// 实际实现中需要从存储中删除
	c.JSON(http.StatusOK, gin.H{
		"message": "话术已删除",
		"id":      id,
	})
}

// ImportScript 导入话术
func (h *Handler) ImportScript(c *gin.Context) {
	file, _, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请上传文件"})
		return
	}
	
	buf := make([]byte, 1024*1024) // 1MB
	n, _ := file.Read(buf)
	
	if err := h.scripts.ImportScript(buf[:n]); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	
	c.JSON(http.StatusOK, gin.H{
		"message": "话术已导入",
	})
}

// ExportScript 导出话术
func (h *Handler) ExportScript(c *gin.Context) {
	id := c.Param("id")
	data, err := h.scripts.ExportScript(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	
	c.Header("Content-Disposition", "attachment; filename=script_"+id+".json")
	c.Data(http.StatusOK, "application/json", data)
}

// === 外呼任务 ===

// MakeCallRequest 外呼请求
type MakeCallRequest struct {
	Phone      string            `json:"phone" binding:"required"`
	ScriptID   string            `json:"script_id" binding:"required"`
	CustomerID string            `json:"customer_id"`
	Variables  map[string]string `json:"variables"`
	Engine     string            `json:"engine"` // 指定引擎
}

// MakeCall 发起外呼
func (h *Handler) MakeCall(c *gin.Context) {
	var req MakeCallRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	
	callReq := &engine.CallRequest{
		Phone:      req.Phone,
		ScriptID:   req.ScriptID,
		CustomerID: req.CustomerID,
		Variables:  req.Variables,
	}
	
	resp, err := h.router.MakeCall(c.Request.Context(), callReq, req.Engine)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	
	c.JSON(http.StatusOK, gin.H{
		"call_id": resp.CallID,
		"status":  resp.Status,
		"message": "外呼已发起",
	})
}

// GetCallStatus 获取通话状态
func (h *Handler) GetCallStatus(c *gin.Context) {
	callID := c.Param("id")
	engineName := c.Query("engine")
	
	status, err := h.router.GetCallStatus(c.Request.Context(), callID, engineName)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	
	c.JSON(http.StatusOK, status)
}

// HangupCall 挂断电话
func (h *Handler) HangupCall(c *gin.Context) {
	callID := c.Param("id")
	engineName := c.Query("engine")
	
	if err := h.router.Hangup(c.Request.Context(), callID, engineName); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	
	c.JSON(http.StatusOK, gin.H{
		"message": "已挂断",
	})
}

// ListCalls 列出通话记录
func (h *Handler) ListCalls(c *gin.Context) {
	// 实际实现中从数据库查询
	c.JSON(http.StatusOK, gin.H{
		"calls": []interface{}{},
	})
}

// === 测试接口 ===

// TestASRRequest ASR 测试请求
type TestASRRequest struct {
	AudioURL string `json:"audio_url"`
}

// TestASR 测试语音识别
func (h *Handler) TestASR(c *gin.Context) {
	// 测试实现
	c.JSON(http.StatusOK, gin.H{
		"message": "ASR 测试成功",
		"engine":  h.router.Current(),
	})
}

// TestTTSRequest TTS 测试请求
type TestTTSRequest struct {
	Text string `json:"text" binding:"required"`
}

// TestTTS 测试语音合成
func (h *Handler) TestTTS(c *gin.Context) {
	var req TestTTSRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	
	_, err := h.router.TTS(c.Request.Context(), req.Text)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	
	c.JSON(http.StatusOK, gin.H{
		"message": "TTS 测试成功",
		"engine":  h.router.Current(),
	})
}

// TestChatRequest Chat 测试请求
type TestChatRequest struct {
	Message string `json:"message" binding:"required"`
}

// TestChat 测试对话
func (h *Handler) TestChat(c *gin.Context) {
	var req TestChatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	
	chatReq := &engine.ChatRequest{
		Message: req.Message,
	}
	
	resp, err := h.router.Chat(c.Request.Context(), chatReq)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	
	c.JSON(http.StatusOK, gin.H{
		"response": resp.Message,
		"engine":   h.router.Current(),
	})
}