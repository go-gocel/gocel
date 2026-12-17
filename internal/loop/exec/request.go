package exec

import (
	"context"
	"github.com/go-gocel/gocel/internal/admission"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/tools"
)

func requestOf(ctx context.Context, runCtx runctx.RunContext, selected tools.Callable, tool string) RequestOf {
	return func(e admission.Effect, args string) admission.Request {
		r := admission.Request{Effect: e, Resource: admission.NoResource{}, Tool: tool, Args: args}
		if rr, ok := selected.(tools.ResourceResolver); ok && runCtx != nil {
			res, err := rr.ResolveResource(ctx, runCtx, e, args)
			if err != nil {
				r.Resource = admission.Unresolved{Err: err.Error()}
				return r
			}
			if res != nil {
				r.Resource = res
			}
		}
		return r
	}
}
