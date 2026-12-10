package callable_test

import (
	"context"
	"testing"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/tools/callable"
)

func TestNewCallableBuildsCallable(t *testing.T) {
	c, err := callable.New("echo", func(ctx context.Context, env contract.RunContext, args struct {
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
