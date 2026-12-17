package exec

import (
	"context"
	"github.com/go-gocel/gocel/internal/model"
	"io"
)

// mockModel is a minimal model.ChatModel that always answers with "ok".
// It lets tests drive the Executor without a real provider.
//
// mockModel 是最小的 model.ChatModel，总是回答 "ok"，使测试无需真实
// provider 即可驱动 Executor。
type mockModel struct{}

func (m *mockModel) Generate(context.Context, []*model.Message, ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	return model.NewAssistantMessage("ok"), &model.TokenUsage{}, nil
}

func (m *mockModel) Stream(context.Context, []*model.Message, ...model.GenOption) (model.StreamReader, error) {
	return eofStream{}, nil
}

func (m *mockModel) CountTokens(context.Context, []*model.Message, ...model.GenOption) (int, error) {
	return 1, nil
}

// eofStream is an immediately-exhausted StreamReader.
type eofStream struct{}

func (eofStream) Recv() (*model.Message, error) { return nil, io.EOF }
func (eofStream) Close() error                  { return nil }
func (eofStream) Done() <-chan struct{}         { return nil }
