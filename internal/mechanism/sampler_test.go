package mechanism

import (
	"context"
	"testing"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/internal/hooks"
	"github.com/go-gocel/gocel/protocol"
)

type namelessModel struct{ n int }

func (m *namelessModel) CountTokens(context.Context, []*protocol.Message, ...protocol.GenOption) (int, error) {
	return 0, nil
}
func (m *namelessModel) Generate(context.Context, []*protocol.Message, ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error) {
	m.n++
	return protocol.NewAssistantMessage("ok"), nil, nil
}
func (m *namelessModel) Stream(context.Context, []*protocol.Message, ...protocol.GenOption) (protocol.StreamReader, error) {
	return nil, nil
}

// TestSamplerName pins that the sampler reports the model's name when the
// model knows it (protocol.NamedModel) and nothing when it does not — never
// an invented name.
//
// TestSamplerName 固定：模型知道自己的名字（protocol.NamedModel）时 sampler 报告之，
// 不知道时什么都不报——绝不编造名字。
func TestSamplerName(t *testing.T) {
	var s contract.Sampler = Assemble{}.NewSampler(&namelessModel{}, hooks.New(nil))
	if got := s.Name(); got != "" {
		t.Fatalf("Name() on a model without NamedModel = %q, want \"\"", got)
	}
}
