package lifecycle

import (
	"context"
	"fmt"

	"github.com/go-gocel/gocel/internal/extension/abi"
	"github.com/go-gocel/gocel/internal/extension/host"
)

// probeInvoker runs a single trial invocation with empty JSON arguments to
// confirm an anonymous extension does not panic before it is exposed. A
// non-nil error from Invoke is tolerated; a panic is not.
//
// probeInvoker 用空 JSON 参数做一次试调用，确认匿名扩展在暴露前不会 panic。
// Invoke 返回非 nil error 可容忍；panic 不可。
func probeInvoker(ctx context.Context, inv abi.ExtInvoker) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("lifecycle: extension panicked during probe: %v", r)
		}
	}()
	_, _ = inv.Invoke(ctx, nil, "{}")
	return nil
}

// probeHooks runs a single synthetic event to confirm a module does not
// panic before its hooks are exposed. A business error is tolerated.
//
// probeHooks 用一条合成事件确认模块在钩子暴露前不会 panic。业务错误可容忍。
func probeHooks(ctx context.Context, mod abi.ExtHooks) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("lifecycle: module panicked during probe: %v", r)
		}
	}()
	_, _ = mod.OnEvent(ctx, nil, abi.ExtEvent{Type: "probe"})
	return nil
}

// probeArtifact validates an artifact before any of it becomes visible.
// Anonymous single-tool hosts are probed by a trial Invoke; host-named tools
// are not invoked (they may be remote/destructive) and are validated by the
// host at compile time. The interceptor position is probed with a synthetic event.
//
// probeArtifact 在产物任何部分可见前验证它。匿名单工具宿主演进试调用；
// 宿主命名工具不调用（可能是远程/破坏性），由宿主在编译期验证。模块位置用合成
// 事件探测。
func probeArtifact(ctx context.Context, art host.Artifact) error {
	for _, ts := range art.Callables {
		if ts.Ext.Name != "" {
			continue
		}
		if err := probeInvoker(ctx, ts.Inv); err != nil {
			return err
		}
	}
	if art.Interceptors != nil {
		return probeHooks(ctx, art.Interceptors)
	}
	return nil
}

// CloseArtifact releases every resource an artifact holds. It is the single
// cleanup for artifacts rejected during compile/position resolution.
//
// CloseArtifact 释放 artifact 持有的全部资源。它是编译/位置解析期间被拒
// artifact 的唯一清理入口。
func CloseArtifact(art host.Artifact) {
	for _, ts := range art.Callables {
		abi.CloseInvoker(ts.Inv)
	}
	if art.Interceptors != nil {
		abi.CloseHooks(art.Interceptors)
	}
}
