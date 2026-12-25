// examples/logging/main.go —— 日志目的地与级别由使用者通过 WithLogger 决定。
//
// 核心自身不向文件或标准输出写日志：没有 WithLogger 时核心不输出任何日志。
// 这个例子用 Go 标准库 log/slog 自己创建 logger：默认写 stderr，也可由
// GOCEL_LOG_FILE 指向文件；文件由使用者打开并负责关闭。
// 自定义 ChatModel / Conversation 想记录内部日志时，自己持有 logger 即可；
// 复用同一个 *slog.Logger 实例就能与核心落到同一 sink。
//
// 运行方式：GOCEL_BASE_URL=... GOCEL_MODEL=... GOCEL_API_KEY=... go run ./examples/logging
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"

	"github.com/go-gocel/gocel/agent"
)

// openLogWriter 选择日志目的地：默认标准错误，也可由 GOCEL_LOG_FILE 指向文件。
func openLogWriter() (io.Writer, func(), error) {
	path := os.Getenv("GOCEL_LOG_FILE")
	if path == "" {
		return os.Stderr, func() {}, nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, nil, err
	}
	return f, func() { _ = f.Close() }, nil
}

func main() {
	baseURL := os.Getenv("GOCEL_BASE_URL")
	modelName := os.Getenv("GOCEL_MODEL")
	apiKey := os.Getenv("GOCEL_API_KEY")
	if baseURL == "" || modelName == "" || apiKey == "" {
		log.Fatal("set GOCEL_BASE_URL, GOCEL_MODEL, GOCEL_API_KEY first")
	}

	w, closeLog, err := openLogWriter()
	if err != nil {
		log.Fatal("log file: ", err)
	}
	defer closeLog()

	logger := slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	m, err := agent.OpenAI(agent.OpenAIConfig{
		BaseURL: baseURL,
		Model:   modelName,
		APIKey:  apiKey,
	})
	if err != nil {
		log.Fatal("model: ", err)
	}

	a, err := agent.New(
		agent.WithModel(m),
		// 唯一日志入口：logger 决定目的地/格式，level 决定最低级别。
		agent.WithLogger(logger, slog.LevelInfo),
		agent.WithName("logging-demo"),
		agent.WithSystemPrompt("你是一个简洁的助手，回答尽量短。"),
		agent.WithMaxSteps(4),
	)
	if err != nil {
		log.Fatal("agent: ", err)
	}
	defer a.Close()

	res, err := a.RunTurn(context.Background(), a.NewConversation(), a.TurnInput("用一句话解释日志为什么要由使用者注入落点。"))
	if err != nil {
		log.Fatal("run: ", err)
	}
	fmt.Println("模型:", res.Content)
}
