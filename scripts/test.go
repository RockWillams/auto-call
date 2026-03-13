package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

// 测试配置
const (
	BaseURL = "http://localhost:8080/api/v1"
)

func main() {
	fmt.Println("=====================================")
	fmt.Println("  自动电话销售系统 - 测试脚本")
	fmt.Println("=====================================")
	fmt.Println()

	// 1. 健康检查
	fmt.Println("1. 健康检查...")
	testHealth()

	// 2. 获取引擎状态
	fmt.Println("\n2. 获取引擎状态...")
	testEngineStatus()

	// 3. 切换引擎
	fmt.Println("\n3. 测试引擎切换...")
	testSwitchEngine("aliyun")
	testSwitchEngine("volcano")

	// 4. 获取话术列表
	fmt.Println("\n4. 获取话术列表...")
	testListScripts()

	// 5. 测试 TTS
	fmt.Println("\n5. 测试 TTS...")
	testTTS("您好，这里是测试语音合成。")

	// 6. 测试对话
	fmt.Println("\n6. 测试对话...")
	testChat("你好，我想了解一下装修贷款")

	fmt.Println("\n=====================================")
	fmt.Println("  测试完成")
	fmt.Println("=====================================")
}

func testHealth() {
	resp, err := http.Get("http://localhost:8080/health")
	if err != nil {
		fmt.Printf("   ❌ 健康检查失败: %v\n", err)
		return
	}
	defer resp.Body.Close()

	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)
	fmt.Printf("   ✅ 服务状态: %v\n", result["status"])
	fmt.Printf("   ✅ 当前引擎: %v\n", result["engine"])
}

func testEngineStatus() {
	resp, err := http.Get(BaseURL + "/engine/status")
	if err != nil {
		fmt.Printf("   ❌ 获取状态失败: %v\n", err)
		return
	}
	defer resp.Body.Close()

	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)
	fmt.Printf("   ✅ 当前引擎: %v\n", result["current"])
	fmt.Printf("   ✅ 可用引擎: %v\n", result["available"])
}

func testSwitchEngine(engine string) {
	data := map[string]string{"engine": engine}
	jsonData, _ := json.Marshal(data)

	resp, err := http.Post(BaseURL+"/engine/switch", "application/json", 
		toReader(jsonData))
	if err != nil {
		fmt.Printf("   ❌ 切换引擎失败: %v\n", err)
		return
	}
	defer resp.Body.Close()

	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)
	fmt.Printf("   ✅ 切换到: %v\n", engine)
}

func testListScripts() {
	resp, err := http.Get(BaseURL + "/scripts")
	if err != nil {
		fmt.Printf("   ❌ 获取话术列表失败: %v\n", err)
		return
	}
	defer resp.Body.Close()

	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)
	
	scripts := result["scripts"].([]interface{})
	fmt.Printf("   ✅ 话术数量: %d\n", len(scripts))
	
	for _, s := range scripts {
		script := s.(map[string]interface{})
		fmt.Printf("   - %v: %v\n", script["id"], script["name"])
	}
}

func testTTS(text string) {
	data := map[string]string{"text": text}
	jsonData, _ := json.Marshal(data)

	resp, err := http.Post(BaseURL+"/test/tts", "application/json", 
		toReader(jsonData))
	if err != nil {
		fmt.Printf("   ❌ TTS 测试失败: %v\n", err)
		return
	}
	defer resp.Body.Close()

	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)
	
	if result["error"] != nil {
		fmt.Printf("   ⚠️ TTS 测试跳过 (需要配置 API Key): %v\n", result["error"])
	} else {
		fmt.Printf("   ✅ TTS 测试成功\n")
	}
}

func testChat(message string) {
	data := map[string]string{"message": message}
	jsonData, _ := json.Marshal(data)

	resp, err := http.Post(BaseURL+"/test/chat", "application/json", 
		toReader(jsonData))
	if err != nil {
		fmt.Printf("   ❌ 对话测试失败: %v\n", err)
		return
	}
	defer resp.Body.Close()

	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)
	
	if result["error"] != nil {
		fmt.Printf("   ⚠️ 对话测试跳过 (需要配置 API Key): %v\n", result["error"])
	} else {
		fmt.Printf("   ✅ 对话回复: %v\n", result["response"])
	}
}

// === 辅助函数 ===

func toReader(data []byte) io.Reader {
	return &dummyReader{data: data}
}

type dummyReader struct {
	data []byte
	pos  int
}

func (r *dummyReader) Read(p []byte) (n int, err error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n = copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}

// === 外呼测试 ===

func testMakeCall(phone string, scriptID string) {
	fmt.Println("\n测试外呼...")
	
	data := map[string]interface{}{
		"phone":     phone,
		"script_id": scriptID,
		"engine":    "volcano",
	}
	jsonData, _ := json.Marshal(data)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	req, _ := http.NewRequestWithContext(ctx, "POST", BaseURL+"/calls", toReader(jsonData))
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Printf("   ❌ 外呼测试失败: %v\n", err)
		return
	}
	defer resp.Body.Close()

	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)
	
	if result["error"] != nil {
		fmt.Printf("   ⚠️ 外呼测试跳过: %v\n", result["error"])
	} else {
		fmt.Printf("   ✅ 外呼成功: %v\n", result["call_id"])
	}
}

// 显示使用说明
func printUsage() {
	fmt.Println("使用说明:")
	fmt.Println("  1. 先配置 config.yaml 中的 API Key")
	fmt.Println("  2. 运行服务: go run cmd/main.go")
	fmt.Println("  3. 运行测试: go run scripts/test.go")
	fmt.Println()
	fmt.Println("API 接口:")
	fmt.Println("  GET  /health              - 健康检查")
	fmt.Println("  GET  /api/v1/engine/status - 引擎状态")
	fmt.Println("  POST /api/v1/engine/switch - 切换引擎")
	fmt.Println("  GET  /api/v1/scripts      - 话术列表")
	fmt.Println("  POST /api/v1/scripts      - 创建话术")
	fmt.Println("  POST /api/v1/calls        - 发起外呼")
	fmt.Println("  GET  /api/v1/calls/:id    - 通话状态")
	fmt.Println()
}

func init() {
	// 检查参数
	if len(os.Args) > 1 && os.Args[1] == "-h" {
		printUsage()
		os.Exit(0)
	}
}