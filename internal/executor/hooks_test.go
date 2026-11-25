package executor_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	contract "github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/internal/executor"
	"github.com/go-gocel/gocel/protocol"
)

// TestHooks_RegisterFireConcurrent 验证运行中拦截器机制的线程安全：
// 注册/注销与触发并发进行不得产生数据竞争（运行中可改变模块的前提）。
// go test -race 是真正的断言；这里同时验证语义正确性。
func TestHooks_RegisterFireConcurrent(t *testing.T) {
	rt := executor.New(&mockModel{}, nil)

	var wg sync.WaitGroup
	var fired atomic.Int64

	// 触发端：循环调用模型（模拟运行中的引擎步进），直到完成足够次数。
	wg.Add(1)
	go func() {
		defer wg.Done()
		for fired.Load() < 200 {
			if _, _, err := rt.CallModel(context.Background(), nil, []*protocol.Message{protocol.NewUserMessage("x")}); err != nil {
				t.Error(err)
				return
			}
			fired.Add(1)
		}
	}()

	// 注册/注销端：反复挂上并摘掉拦截器（模拟运行中 With / 卸载模块）。
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				off := rt.OnInterceptor(func(ctx context.Context, runCtx contract.RunContext, call *contract.Call, next contract.Next) (*contract.CallResult, error) {
					return next(ctx, call)
				})
				off()
			}
		}()
	}

	wg.Wait()
	if fired.Load() == 0 {
		t.Fatal("fire loop never ran")
	}
}

// TestHooks_UnregisterIsEffectiveAcrossSnapshot 验证注销在并发下最终生效：
// 摘除后的拦截器不得再被触发。
func TestHooks_UnregisterIsEffectiveAcrossSnapshot(t *testing.T) {
	rt := executor.New(&mockModel{}, nil)
	var mu sync.Mutex
	hits := 0
	off := rt.OnInterceptor(func(ctx context.Context, runCtx contract.RunContext, call *contract.Call, next contract.Next) (*contract.CallResult, error) {
		mu.Lock()
		hits++
		mu.Unlock()
		return next(ctx, call)
	})
	_, _, _ = rt.CallModel(context.Background(), nil, []*protocol.Message{protocol.NewUserMessage("x")})
	off()
	_, _, _ = rt.CallModel(context.Background(), nil, []*protocol.Message{protocol.NewUserMessage("x")})
	mu.Lock()
	defer mu.Unlock()
	if hits != 1 {
		t.Fatalf("hits = %d, want 1 (unregistered interceptor must not fire)", hits)
	}
}
