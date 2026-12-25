package jsonrpc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/go-gocel/gocel/internal/obs"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-gocel/gocel/internal/extension/abi"
)

// TestHelperProcess is a test-only entry point: the jsonrpc host launches the
// test binary itself as a service via `-test.run=TestHelperProcess`, so the
// test needs no external language runtime. The child reads JSON-RPC requests
// on stdin, answers "invoke" by echoing the args prefixed with "echo:", and
// answers "on_event" by echoing the event — or, for a "block_me" event type,
// with a JSON-RPC error (to prove blocking crosses the wire).
//
// TestHelperProcess 是仅测试的入口：jsonrpc 宿主经
// `-test.run=TestHelperProcess` 把测试二进制自身作为服务启动，故测试无需
// 外部语言运行时。子进程读 stdin 的 JSON-RPC 请求，以 "echo:" 前缀回显 args
// 来应答 "invoke"，回显事件来应答 "on_event"——若事件类型为 "block_me" 则以
// JSON-RPC error 应答（证明阻断跨线传播）。
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_JSONRPC_HELPER") != "1" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	w := bufio.NewWriter(os.Stdout)
	for sc.Scan() {
		var req struct {
			ID     int64           `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			continue
		}

		resp := map[string]any{"jsonrpc": "2.0", "id": req.ID}
		switch req.Method {
		case "invoke":
			var p struct {
				Args string `json:"args"`
			}
			_ = json.Unmarshal(req.Params, &p)
			resp["result"] = map[string]string{"result": "echo:" + p.Args}
		case "on_event":
			var p struct {
				Event abi.ExtEvent `json:"event"`
			}
			_ = json.Unmarshal(req.Params, &p)
			switch p.Event.Type {
			case "block_me":
				resp["error"] = map[string]any{"code": -32000, "message": "blocked"}
			case "rewrite_me":
				if p.Event.Payload == nil {
					p.Event.Payload = map[string]any{}
				}
				p.Event.Payload["args"] = "rewritten"
				resp["result"] = p.Event
			default:
				resp["result"] = p.Event
			}
		default:
			resp["error"] = map[string]any{"code": -32601, "message": "method not found"}
		}
		data, _ := json.Marshal(resp)
		w.Write(data)
		w.WriteByte('\n')
		w.Flush()
	}
}

// helperCode returns the launch spec that points at the test binary itself as
// the service process, declaring the given methods.
//
// helperCode 返回指向测试二进制自身作为服务进程的启动描述，声明给定方法。
func helperCode(t *testing.T, methods ...string) []byte {
	t.Helper()
	code, err := json.Marshal(launchSpec{
		Command: os.Args[0],
		Args:    []string{"-test.run=TestHelperProcess"},
		Methods: methods,
	})
	if err != nil {
		t.Fatalf("marshal spec: %v", err)
	}
	return code
}

func TestInvokeEchoesThroughService(t *testing.T) {
	t.Setenv("GO_WANT_JSONRPC_HELPER", "1")
	art, err := Compiler(context.Background(), nil, helperCode(t, "invoke"))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	if len(art.Callables) == 0 {
		t.Fatal("Compiler must provide the callable position for method 'invoke'")
	}
	if art.Interceptors != nil {
		t.Fatal("Compiler must not provide the interceptor position when only 'invoke' is declared")
	}
	defer art.Callables[0].Inv.(abi.CloseableInvoker).Close()

	got, err := art.Callables[0].Inv.Invoke(context.Background(), nil, `{"a":1}`)
	if err != nil {
		t.Fatalf("Invoke err = %v", err)
	}
	if got != `echo:{"a":1}` {
		t.Fatalf("Invoke = %q, want echo:{\"a\":1}", got)
	}
}

func TestOnEventThroughService(t *testing.T) {
	t.Setenv("GO_WANT_JSONRPC_HELPER", "1")
	art, err := Compiler(context.Background(), nil, helperCode(t, "on_event"))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	if art.Interceptors == nil {
		t.Fatal("Compiler must provide the interceptor position for method 'on_event'")
	}
	if len(art.Callables) != 0 {
		t.Fatal("Compiler must not provide the callable position when only 'on_event' is declared")
	}
	defer art.Interceptors.(abi.CloseableHooks).Close()

	evt := abi.ExtEvent{Type: abi.EventToolCall, Payload: map[string]any{"name": "shell"}}
	out, err := art.Interceptors.OnEvent(context.Background(), nil, evt)
	if err != nil {
		t.Fatalf("OnEvent err = %v", err)
	}
	if out.Type != abi.EventToolCall {
		t.Fatalf("OnEvent type = %q, want %q", out.Type, abi.EventToolCall)
	}

	// A block_me event must come back as an error.
	if _, err := art.Interceptors.OnEvent(context.Background(), nil, abi.ExtEvent{Type: "block_me"}); err == nil {
		t.Fatal("OnEvent must propagate a JSON-RPC error as a block")
	}

	// A rewrite_me event must carry the service's edited payload back across
	// the process boundary.
	out, err = art.Interceptors.OnEvent(context.Background(), nil, abi.ExtEvent{
		Type:    "rewrite_me",
		Payload: map[string]any{"args": "original"},
	})
	if err != nil {
		t.Fatalf("OnEvent rewrite err = %v", err)
	}
	if got := out.Payload["args"]; got != "rewritten" {
		t.Fatalf("rewritten args = %v, want rewritten", got)
	}
}

func TestCompilerProvidesBothPositions(t *testing.T) {
	t.Setenv("GO_WANT_JSONRPC_HELPER", "1")
	art, err := Compiler(context.Background(), nil, helperCode(t, "invoke", "on_event"))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	if len(art.Callables) == 0 || art.Interceptors == nil {
		t.Fatalf("Compiler must provide both positions, got invoker=%v hooks=%v", len(art.Callables) != 0, art.Interceptors != nil)
	}
	defer art.Callables[0].Inv.(abi.CloseableInvoker).Close()
}

func TestCompilerRejectsUnknownMethod(t *testing.T) {
	t.Setenv("GO_WANT_JSONRPC_HELPER", "1")
	_, err := Compiler(context.Background(), nil, helperCode(t, "nope"))
	if err == nil {
		t.Fatal("Compiler must reject an unknown declared method")
	}
}

func TestCompilerRejectsEmptyCommand(t *testing.T) {
	_, err := Compiler(context.Background(), nil, []byte(`{"command":""}`))
	if err == nil {
		t.Fatal("Compiler must reject empty command")
	}
}

func TestCompilerRejectsInvalidSpec(t *testing.T) {
	_, err := Compiler(context.Background(), nil, []byte("not json"))
	if err == nil {
		t.Fatal("Compiler must reject invalid spec JSON")
	}
}

// TestServiceProcessOutlivesCallerContext pins process ownership: the service
// process belongs to the invoker (explicit Close), never to the context that
// happened to start it. Otherwise an extension installed during one run would
// die the moment that run ended.
//
// TestServiceProcessOutlivesCallerContext 固定进程归属：服务进程属于 invoker
// （显式 Close），绝不属于恰好启动它的 context。否则一次运行中安装的扩展会在
// 该运行结束的瞬间死亡。
func TestServiceProcessOutlivesCallerContext(t *testing.T) {
	if _, err := os.Stat("/proc"); err != nil {
		t.Skip("procfs not available")
	}
	t.Setenv("GO_WANT_JSONRPC_HELPER", "1")
	ctx, cancel := context.WithCancel(context.Background())
	art, err := Compiler(ctx, nil, helperCode(t, "invoke"))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	inv := art.Callables[0].Inv.(*invoker)
	defer func() { _ = inv.Close() }()
	pid := inv.cmd.Process.Pid

	cancel() // the caller goes away
	time.Sleep(100 * time.Millisecond)

	if !processAlive(pid) {
		t.Fatal("the service process died with the caller's context")
	}
}

// processAlive reports whether a PID is a live process rather than a reaped-
// pending zombie. A killed-but-unwaited child shows as 'Z', which a signal
// probe (kill 0) cannot distinguish from alive.
//
// processAlive 报告 PID 是活动进程而非等待回收的僵尸。被杀但未 wait 的子进程
// 显示为 'Z'，这是信号探测（kill 0）无法与存活区分的。
func processAlive(pid int) bool {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	i := strings.LastIndexByte(string(data), ')')
	if i < 0 || i+2 >= len(data) {
		return false
	}
	return data[i+2] != 'Z'
}

func TestJSONRPCInvokeLogsThroughContext(t *testing.T) {
	t.Setenv("GO_WANT_JSONRPC_HELPER", "1")
	art, err := Compiler(context.Background(), nil, helperCode(t, "invoke"))
	if err != nil {
		t.Fatalf("Compiler: %v", err)
	}
	defer art.Callables[0].Inv.(abi.CloseableInvoker).Close()
	var buf bytes.Buffer
	ctx := obs.ContextWithLogger(context.Background(), slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	if _, err := art.Callables[0].Inv.Invoke(ctx, nil, `{"a":1}`); err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	if !strings.Contains(buf.String(), "jsonrpc request finished") {
		t.Fatalf("jsonrpc diagnostics missing: %q", buf.String())
	}
}
