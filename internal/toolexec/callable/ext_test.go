package callable_test

import (
	"context"
	"github.com/go-gocel/gocel/extension"
	"testing"

	"github.com/go-gocel/gocel/internal/toolexec/callable"
)

func TestNewCallableBuildsCallable(t *testing.T) {
	c, err := callable.New("echo", func(ctx context.Context, env extension.Run, args struct {
		Who string `json:"who"`
	}) string {
		return "echo: " + args.Who
	}, callable.WithDescription("echo back"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.Name() != "echo" || c.Description() != "echo back" {
		t.Fatalf("callable = %q/%q", c.Name(), c.Description())
	}
	out, err := c.Run(context.Background(), nil, `{"who":"x"}`)
	if err != nil || out != "echo: x" {
		t.Fatalf("run = %q, %v", out, err)
	}
}
