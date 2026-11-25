package executor_test

import (
	"context"
	"testing"

	"github.com/go-gocel/gocel/internal/executor"
	"github.com/go-gocel/gocel/protocol"
)

// TestCallModelAllowsSingleSystem 确认合法列表（单 system 或无 system）不被误伤。
func TestCallModelAllowsSingleSystem(t *testing.T) {
	rt := executor.New(&mockModel{}, nil)
	msgs := []*protocol.Message{protocol.NewSystemMessage("first"), protocol.NewUserMessage("hi")}
	if _, _, err := rt.CallModel(context.Background(), nil, msgs); err != nil {
		t.Fatalf("single system rejected: %v", err)
	}
}
