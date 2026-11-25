package executor_test

import (
	"context"
	"io"

	"github.com/go-gocel/gocel/protocol"
)

// mockModel is a minimal protocol.ChatModel that always answers with "ok".
// It lets tests drive the Executor without a real provider.
//
// mockModel 是最小的 protocol.ChatModel，总是回答 "ok"，使测试无需真实
// provider 即可驱动 Executor。
type mockModel struct{}

func (m *mockModel) Generate(context.Context, []*protocol.Message, ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error) {
	return protocol.NewAssistantMessage("ok"), &protocol.TokenUsage{}, nil
}

func (m *mockModel) Stream(context.Context, []*protocol.Message, ...protocol.GenOption) (protocol.StreamReader, error) {
	return eofStream{}, nil
}

func (m *mockModel) CountTokens(context.Context, []*protocol.Message, ...protocol.GenOption) (int, error) {
	return 1, nil
}

// eofStream is an immediately-exhausted StreamReader.
type eofStream struct{}

func (eofStream) Recv() (*protocol.Message, error) { return nil, io.EOF }
func (eofStream) Close() error                     { return nil }
func (eofStream) Done() <-chan struct{}            { return nil }
