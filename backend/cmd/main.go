package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"auto-call/internal/api"
	"auto-call/internal/config"
	"auto-call/internal/engine"
	"auto-call/internal/script"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func main() {
	// 1. 加载配置
	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		configPath = "config.yaml"
	}
	
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}
	
	// 2. 初始化日志
	logger, err := zap.NewProduction()
	if err != nil {
		log.Fatalf("初始化日志失败: %v", err)
	}
	defer logger.Sync()
	
	// 3. 初始化引擎路由器
	router := engine.NewRouter(cfg, logger)
	
	// 4. 初始化话术引擎
	scriptEngine := script.NewScriptEngine(logger)
	
	// 加载示例话术
	loadSampleScripts(scriptEngine)
	
	// 5. 初始化 HTTP 服务
	gin.SetMode(cfg.Server.Mode)
	
	httpEngine := gin.Default()
	
	// CORS 中间件
	httpEngine.Use(func(c *gin.Context) {
		c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}
		
		c.Next()
	})
	
	// 注册路由
	handler := api.NewHandler(router, scriptEngine, logger)
	handler.SetupRoutes(httpEngine)
	
	// 健康检查
	httpEngine.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "ok",
			"version": "1.0.0",
			"engine":  router.Current(),
		})
	})
	
	// 6. 启动服务
	srv := &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.Server.Port),
		Handler: httpEngine,
	}
	
	go func() {
		logger.Info("服务启动", zap.Int("port", cfg.Server.Port))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("服务启动失败: %v", err)
		}
	}()
	
	// 7. 优雅关闭
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	
	logger.Info("服务正在关闭...")
	
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	
	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("服务关闭失败", zap.Error(err))
	}
	
	logger.Info("服务已关闭")
}

// loadSampleScripts 加载示例话术
func loadSampleScripts(engine *script.ScriptEngine) {
	// 建行装修贷话术
	jianhangLoan := &script.Script{
		ID:          "jianhang_loan_001",
		Name:        "建行装修贷款话术",
		Description: "建设银行装修分期贷款电话销售话术",
		Product: script.ProductInfo{
			Name:        "建行装修分期贷款",
			Description: "低息、高额度、纯信用的装修专项贷款",
			Price:       "月息1.8厘，年化2.16%",
			Features: []string{
				"最高100万额度",
				"纯信用，无需抵押",
				"1-3天快速放款",
				"最长60期分期",
			},
			Benefits: []string{
				"装修资金无忧",
				"利息比信用卡低一半",
				"灵活还款，提前无违约金",
			},
		},
		Flow: []script.FlowNode{
			{
				ID:        "greeting",
				Name:      "开场白",
				Type:      "greeting",
				Content:   "喂，您好！我是建设银行个贷中心的小张。我行推出一个装修备用金的活动，利息低至1.8厘，额度最高100万，花30秒给您介绍一下？",
				NextNodes: []string{"intro"},
			},
			{
				ID:        "intro",
				Name:      "产品介绍",
				Type:      "pitch",
				Content:   "这是我行专门针对有房屋装修需求的业主提供的纯信用贷款产品。一万元一个月利息才18元，额度是根据房屋面积评估的，成都一般是3000元一平米。您看可以加您微信详细介绍一下吗？",
				NextNodes: []string{"ask_quota", "ask_contact"},
			},
			{
				ID:        "ask_quota",
				Name:      "询问额度",
				Type:      "pitch",
				Content:   "您房子大概多大？我帮您算算能贷多少额度。",
				NextNodes: []string{"closing"},
			},
			{
				ID:        "ask_contact",
				Name:      "索要联系方式",
				Type:      "closing",
				Content:   "这样吧，稍后我让客户经理加您微信，给您详细介绍一下产品细节。您手机号是微信号吗？",
				NextNodes: []string{"end"},
			},
			{
				ID:        "closing",
				Name:      "促成",
				Type:      "closing",
				Content:   "好的，那我这边先加您微信。稍后会有专业的客户经理联系您，给您提供一对一的服务。感谢您的接听，祝您生活愉快！",
				NextNodes: []string{"end"},
			},
			{
				ID:        "end",
				Name:      "结束",
				Type:      "closing",
				Content:   "感谢您的接听，祝您生活愉快，再见！",
			},
		},
		Objections: []script.ObjectionHandler{
			{
				Keyword:   "不需要",
				Intent:    "reject",
				Responses: []string{"您不缺钱没关系呀！这个额度是免费的，不用不产生利息。可以先申请一笔放在那里备用，万一装修有额外开支随时可以用。"},
			},
			{
				Keyword:   "利息高",
				Intent:    "price_concern",
				Responses: []string{"装修贷1.8厘是市面上最低的了。信用卡分期要6-8厘，装修公司贷款要3-4厘。我们这是银行直营，没有中间商赚差价。"},
			},
			{
				Keyword:   "考虑一下",
				Intent:    "stall",
				Responses: []string{"没问题！贷款是大事确实要考虑。这样，我先加您微信，发个详细的产品说明给您，您慢慢看。有问题随时问我。"},
			},
			{
				Keyword:   "怎么办理",
				Intent:    "interest",
				Responses: []string{"很简单！只需要身份证、房产证这些基本材料，我们客户经理可以上门办理，最快当天就能放款。"},
			},
		},
		Greetings: []string{
			"喂，您好！我是建设银行个贷中心的小张...",
		},
		Closings: []string{
			"好的，感谢您的接听，祝您生活愉快！",
		},
	}
	
	engine.LoadScript(jianhangLoan)
}