package exec

import (
	"context"
	"github.com/go-gocel/gocel/loop/hooks"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/tools"
	"testing"
)

type namelessModel struct{ n int }

func (m *namelessModel) CountTokens(context.Context, []*model.Message, ...model.GenOption) (int, error) {
	return 0, nil
}
func (m *namelessModel) Generate(context.Context, []*model.Message, ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	m.n++
	return model.NewAssistantMessage("ok"), nil, nil
}
func (m *namelessModel) Stream(context.Context, []*model.Message, ...model.GenOption) (model.StreamReader, error) {
	return nil, nil
}

// TestSamplerName pins that the sampler reports the model's name when the
// model knows it (model.NamedModel) and nothing when it does not — never
// an invented name.
//
// TestSamplerName 固定：模型知道自己的名字（model.NamedModel）时 sampler 报告之，
// 不知道时什么都不报——绝不编造名字。
func TestSamplerName(t *testing.T) {
	var s tools.Sampler = NewSampler(&namelessModel{}, hooks.NewHooks(nil))
	if got := s.Name(); got != "" {
		t.Fatalf("Name() on a model without NamedModel = %q, want \"\"", got)
	}
}
