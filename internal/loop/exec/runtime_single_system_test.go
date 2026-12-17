package exec

import (
	"context"
	"github.com/go-gocel/gocel/internal/model"
	"testing"
)

// TestCallModelAllowsSingleSystem 确认合法列表（单 system 或无 system）不被误伤。
func TestCallModelAllowsSingleSystem(t *testing.T) {
	rt := NewExecutor(&mockModel{}, nil)
	msgs := []*model.Message{model.NewSystemMessage("first"), model.NewUserMessage("hi")}
	if _, _, err := rt.CallModel(context.Background(), nil, msgs); err != nil {
		t.Fatalf("single system rejected: %v", err)
	}
}
