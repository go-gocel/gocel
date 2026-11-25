package model_test

import (
	"context"
	"errors"
	"testing"

	"github.com/go-gocel/gocel/builtin/model"
	"github.com/go-gocel/gocel/protocol"
)

// TestNew_DefaultsToOpenAI pins the zero-Kind default: a caller naming only the
// three required values gets a working provider.
//
// TestNew_DefaultsToOpenAI 锁定零值 Kind 的默认：只给出三个必备值的调用方得到可用
// 的提供方。
func TestNew_DefaultsToOpenAI(t *testing.T) {
	m, err := model.New(model.Spec{BaseURL: "http://x", Model: "m", APIKey: "k"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if m == nil {
		t.Fatal("New returned a nil model")
	}
	if _, ok := m.(protocol.ContextWindower); !ok {
		t.Fatal("model must satisfy protocol.ContextWindower")
	}
	n, err := m.CountTokens(context.Background(), []*protocol.Message{protocol.NewUserMessage("hi")})
	if err != nil || n != 0 {
		t.Fatalf("CountTokens = (%d, %v), want (0, nil)", n, err)
	}
}

// TestNew_RejectsUnknownKind pins entry validation for a dialect the layer does
// not implement.
//
// TestNew_RejectsUnknownKind 锁定对本层未实现的方言的入口校验。
func TestNew_RejectsUnknownKind(t *testing.T) {
	_, err := model.New(model.Spec{Kind: model.Kind("not-a-dialect"), BaseURL: "http://x", Model: "m", APIKey: "k"})
	if !errors.Is(err, model.ErrUnknownKind) {
		t.Fatalf("err = %v, want ErrUnknownKind", err)
	}
}

// TestNew_BuildsEachKind pins that each dialect is reachable through the single
// factory, so a host switches dialects by naming a Kind and never by importing a
// dialect package.
//
// TestNew_BuildsEachKind 锁定每个方言都可经唯一工厂达达，使宿主换方言只需命名
// Kind，而无需 import 方言包。
func TestNew_BuildsEachKind(t *testing.T) {
	for _, kind := range []model.Kind{model.OpenAI, model.Anthropic, model.Gemini} {
		m, err := model.New(model.Spec{Kind: kind, BaseURL: "http://x", Model: "m", APIKey: "k"})
		if err != nil {
			t.Fatalf("kind %q: New: %v", kind, err)
		}
		if _, ok := m.(protocol.ContextWindower); !ok {
			t.Fatalf("kind %q: model must satisfy protocol.ContextWindower", kind)
		}
	}
}

// TestNew_KindsAreDistinct pins that the Kind values differ, so a spec naming one
// dialect cannot silently resolve to another.
//
// TestNew_KindsAreDistinct 锁定各 Kind 值互不相同，使命名一个方言的 spec 不会
// 静默解析为另一个。
func TestNew_KindsAreDistinct(t *testing.T) {
	seen := map[model.Kind]bool{}
	for _, kind := range []model.Kind{model.OpenAI, model.Anthropic, model.Gemini} {
		if kind == "" {
			t.Fatal("a Kind must not be empty (empty means the default)")
		}
		if seen[kind] {
			t.Fatalf("duplicate Kind %q", kind)
		}
		seen[kind] = true
	}
}
