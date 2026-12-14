package exec

import (
	"context"
	"testing"

	extcontract "github.com/go-gocel/gocel/extension/contract"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/tools"
)

// foreignRegistrar is an extcontract.Registrar that is not the collection
// hooks.NewHooks produced.
type foreignRegistrar struct{}

func (foreignRegistrar) OnInterceptor(fn tools.Interceptor) func() { return func() {} }

// TestWithHooksRejectsForeignRegistrar pins the loud-failure contract: a
// foreign registrar cannot supply the ordered snapshot the Executor reads, and
// silently falling back to an empty chain would drop every registered
// interceptor without a diagnostic. Construction must panic.
func TestWithHooksRejectsForeignRegistrar(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("WithHooks accepted a foreign registrar; interceptors would be silently dropped")
		}
	}()
	_ = WithHooks(foreignRegistrar{})
}

// TestNewSamplerRejectsForeignRegistrar pins the same contract for the
// sampler: it reads the interceptor chain for every sampling call, so a
// foreign registrar must fail loudly too.
func TestNewSamplerRejectsForeignRegistrar(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("NewSampler accepted a foreign registrar; interceptors would be silently dropped")
		}
	}()
	var r extcontract.Registrar = foreignRegistrar{}
	_ = NewSampler(&recordingModel{}, r)
}

// recordingModel is a minimal ChatModel fake for construction.
type recordingModel struct{}

func (recordingModel) CountTokens(context.Context, []*model.Message, ...model.GenOption) (int, error) {
	return 0, nil
}
func (recordingModel) Generate(context.Context, []*model.Message, ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	return nil, nil, nil
}
func (recordingModel) Stream(context.Context, []*model.Message, ...model.GenOption) (model.StreamReader, error) {
	return nil, nil
}
