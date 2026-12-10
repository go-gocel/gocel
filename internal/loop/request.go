package loop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	contract "github.com/go-gocel/gocel/contract"
	"sync"
	"time"

	"github.com/go-gocel/gocel/protocol"
)

func requestOf(ctx context.Context, runCtx contract.RunContext, selected contract.Callable, tool, args string) contract.RequestOf {
	return func(e protocol.Effect) protocol.Request {
		r := protocol.Request{Effect: e, Resource: protocol.NoResource{}, Tool: tool, Args: args}
		if rr, ok := selected.(contract.ResourceResolver); ok && runCtx != nil {
			res, err := rr.ResolveResource(ctx, runCtx, e, args)
			if err != nil {
				r.Resource = protocol.Unresolved{Err: err.Error()}
				return r
			}
			if res != nil {
				r.Resource = res
			}
		}
		return r
	}
}

