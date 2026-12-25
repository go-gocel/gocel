package wasm

import (
	"bytes"
	"context"
	"github.com/go-gocel/gocel/internal/obs"
	"log/slog"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/internal/extension/abi"
)

// testEchoWasm returns a minimal wasm module exporting "invoke" that copies
// its args buffer into the result buffer and returns the args length — a
// faithful echo of the double-buffer ABI. Generated inline so tests need no
// external .wasm asset.
//
// testEchoWasm 返回一个导出 "invoke" 的最小 wasm 模块：把 args 缓冲拷贝进
// result 缓冲并返回 args 长度——双缓冲 ABI 的忠实 echo。内联生成，测试无需
// 外部 .wasm 资源。
func testEchoWasm() []byte {
	var b []byte
	b = append(b, 0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00)
	typeSec := []byte{0x01, 0x60, 0x04, 0x7f, 0x7f, 0x7f, 0x7f, 0x01, 0x7f}
	b = append(b, 0x01, byte(len(typeSec)))
	b = append(b, typeSec...)
	b = append(b, 0x03, 0x02, 0x01, 0x00)
	b = append(b, 0x05, 0x03, 0x01, 0x00, 0x01)
	exportSec := []byte{
		0x02,
		0x06, 'm', 'e', 'm', 'o', 'r', 'y', 0x02, 0x00,
		0x06, 'i', 'n', 'v', 'o', 'k', 'e', 0x00, 0x00,
	}
	b = append(b, 0x07, byte(len(exportSec)))
	b = append(b, exportSec...)
	codeBody := []byte{
		0x00,
		0x20, 0x02,
		0x20, 0x00,
		0x20, 0x01,
		0xFC, 0x0A, 0x00, 0x00,
		0x20, 0x01,
		0x0B,
	}
	codeSec := append([]byte{0x01}, byte(len(codeBody)))
	codeSec = append(codeSec, codeBody...)
	b = append(b, 0x0A, byte(len(codeSec)))
	b = append(b, codeSec...)
	return b
}

func TestCompileReturnsExtInvoker(t *testing.T) {
	inv, err := Compile(context.Background(), testEchoWasm())
	if err != nil {
		t.Fatalf("Compile err = %v", err)
	}
	var _ abi.ExtInvoker = inv
}

func TestInvokeEchoesArgs(t *testing.T) {
	inv, err := Compile(context.Background(), testEchoWasm())
	if err != nil {
		t.Fatalf("Compile err = %v", err)
	}
	got, err := inv.Invoke(context.Background(), nil, `{"a":1}`)
	if err != nil {
		t.Fatalf("Invoke err = %v", err)
	}
	if got != `{"a":1}` {
		t.Fatalf("Invoke = %q, want {\"a\":1}", got)
	}
}

func TestCompileRejectsMissingInvoke(t *testing.T) {
	// A minimal module with no "invoke" export: just a memory.
	var b []byte
	b = append(b, 0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00)
	b = append(b, 0x05, 0x03, 0x01, 0x00, 0x01) // memory section only
	_, err := Compile(context.Background(), b)
	if err == nil {
		t.Fatal("Compile must fail when invoke is not exported")
	}
}

func TestCompileRejectsInvalidWasm(t *testing.T) {
	_, err := Compile(context.Background(), []byte("not wasm"))
	if err == nil {
		t.Fatal("Compile must fail on invalid wasm")
	}
}

// wasmExporting builds a wasm module exporting a memory plus the named
// functions, all using the echo body (copy args into the result buffer). It is
// the fixture generator for the callable ("invoke") and hooks ("on_event")
// positions.
//
// wasmExporting 构建导出 memory 加指定名字函数的 wasm 模块，全部使用 echo 体
// （把 args 拷进结果缓冲）。它是工具（"invoke"）与模块（"on_event"）位置的
// 测试夹具生成器。
func wasmExporting(names ...string) []byte {
	var b []byte
	b = append(b, 0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00)
	typeSec := []byte{0x01, 0x60, 0x04, 0x7f, 0x7f, 0x7f, 0x7f, 0x01, 0x7f}
	b = append(b, 0x01, byte(len(typeSec)))
	b = append(b, typeSec...)
	b = append(b, 0x03, 0x02, 0x01, 0x00)
	b = append(b, 0x05, 0x03, 0x01, 0x00, 0x01)

	export := []byte{byte(1 + len(names))}
	export = append(export, 0x06, 'm', 'e', 'm', 'o', 'r', 'y', 0x02, 0x00)
	for _, n := range names {
		export = append(export, byte(len(n)))
		export = append(export, n...)
		export = append(export, 0x00, 0x00)
	}
	b = append(b, 0x07, byte(len(export)))
	b = append(b, export...)

	codeBody := []byte{
		0x00, 0x20, 0x02, 0x20, 0x00, 0x20, 0x01,
		0xFC, 0x0A, 0x00, 0x00, 0x20, 0x01, 0x0B,
	}
	codeSec := append([]byte{0x01}, byte(len(codeBody)))
	codeSec = append(codeSec, codeBody...)
	b = append(b, 0x0A, byte(len(codeSec)))
	b = append(b, codeSec...)
	return b
}

func TestCompileArtifactHooksOnly(t *testing.T) {
	art, err := CompileArtifact(context.Background(), wasmExporting("on_event"))
	if err != nil {
		t.Fatalf("CompileArtifact err = %v", err)
	}
	if len(art.Callables) != 0 {
		t.Fatal("a hooks-only binary must not provide the callable position")
	}
	if art.Interceptors == nil {
		t.Fatal("CompileArtifact must provide the interceptor position for on_event")
	}

	ext, err := art.Interceptors.OnEvent(context.Background(), nil, abi.ExtEvent{
		Type:    abi.EventToolCall,
		Payload: map[string]any{"name": "shell"},
	})
	if err != nil {
		t.Fatalf("OnEvent err = %v", err)
	}
	if ext.Type != abi.EventToolCall || ext.Payload["name"] != "shell" {
		t.Fatalf("OnEvent = %+v, want the echoed event", ext)
	}
	_ = art.Interceptors.(abi.CloseableHooks).Close()
}

func TestCompileArtifactBothPositions(t *testing.T) {
	art, err := CompileArtifact(context.Background(), wasmExporting("invoke", "on_event"))
	if err != nil {
		t.Fatalf("CompileArtifact err = %v", err)
	}
	if len(art.Callables) == 0 || art.Interceptors == nil {
		t.Fatalf("both positions expected, got invoker=%v hooks=%v", len(art.Callables) != 0, art.Interceptors != nil)
	}
	if _, err := art.Callables[0].Inv.Invoke(context.Background(), nil, `{"a":1}`); err != nil {
		t.Fatalf("Invoke err = %v", err)
	}
	if _, err := art.Interceptors.OnEvent(context.Background(), nil, abi.ExtEvent{Type: "t"}); err != nil {
		t.Fatalf("OnEvent err = %v", err)
	}
	// Both views share one instance; closing via either is idempotent.
	_ = art.Callables[0].Inv.(abi.CloseableInvoker).Close()
	_ = art.Interceptors.(abi.CloseableHooks).Close()
}

func TestCompileArtifactRejectsNoPosition(t *testing.T) {
	// Only a memory export: neither position is available.
	_, err := CompileArtifact(context.Background(), wasmExporting())
	if err == nil {
		t.Fatal("CompileArtifact must fail when neither invoke nor on_event is exported")
	}
}

// leb128 encodes x as unsigned LEB128 (identical to signed for x < 2^31).
// leb128 把 x 编码为无符号 LEB128（x < 2^31 时与有符号一致）。
func leb128(x uint32) []byte {
	var out []byte
	for {
		b := byte(x & 0x7f)
		x >>= 7
		if x != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if x == 0 {
			return out
		}
	}
}

// wasmRewritingOnEvent builds a wasm module whose on_event export ignores the
// input and returns a fixed JSON object stored in a data segment. It is the
// transport-level proof that a module can REWRITE an event: the constant is
// an ExtEvent whose payload carries a writable field.
//
// wasmRewritingOnEvent 构建一个 wasm 模块：其 on_event 导出忽略输入，返回存储
// 在数据段中的固定 JSON 对象。它是「模块可改写事件」的传输层证明：常量是一个
// 载荷携带可写字段的 ExtEvent。
func wasmRewritingOnEvent(constant string) []byte {
	const dataOffset = 60000 // past args+result buffer, within one 64KiB page
	var b []byte
	b = append(b, 0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00)
	typeSec := []byte{0x01, 0x60, 0x04, 0x7f, 0x7f, 0x7f, 0x7f, 0x01, 0x7f}
	b = append(b, 0x01, byte(len(typeSec)))
	b = append(b, typeSec...)
	b = append(b, 0x03, 0x02, 0x01, 0x00)
	b = append(b, 0x05, 0x03, 0x01, 0x00, 0x01)

	// Exports: memory + on_event.
	export := []byte{0x02}
	export = append(export, 0x06, 'm', 'e', 'm', 'o', 'r', 'y', 0x02, 0x00)
	export = append(export, 0x08)
	export = append(export, "on_event"...)
	export = append(export, 0x00, 0x00)
	b = append(b, 0x07, byte(len(export)))
	b = append(b, export...)

	// Code: memory.copy(result_ptr, dataOffset, len); return len.
	codeBody := []byte{0x00, 0x20, 0x02, 0x41}
	codeBody = append(codeBody, leb128(dataOffset)...)
	codeBody = append(codeBody, 0x41)
	codeBody = append(codeBody, leb128(uint32(len(constant)))...)
	codeBody = append(codeBody, 0xFC, 0x0A, 0x00, 0x00, 0x41)
	codeBody = append(codeBody, leb128(uint32(len(constant)))...)
	codeBody = append(codeBody, 0x0B)
	codeSec := append([]byte{0x01}, byte(len(codeBody)))
	codeSec = append(codeSec, codeBody...)
	b = append(b, 0x0A, byte(len(codeSec)))
	b = append(b, codeSec...)

	// Data segment: active, memory 0, offset=dataOffset, init=constant.
	data := []byte{0x01, 0x00, 0x41}
	data = append(data, leb128(dataOffset)...)
	data = append(data, 0x0B)
	data = append(data, leb128(uint32(len(constant)))...)
	data = append(data, constant...)
	b = append(b, 0x0B, byte(len(data)))
	b = append(b, data...)
	return b
}

func TestHooksCanRewriteEvent(t *testing.T) {
	const constant = `{"type":"tool_call","payload":{"args":"{\"safe\":true}"}}`
	art, err := CompileArtifact(context.Background(), wasmRewritingOnEvent(constant))
	if err != nil {
		t.Fatalf("CompileArtifact err = %v", err)
	}
	if art.Interceptors == nil {
		t.Fatal("interceptor position expected")
	}

	out, err := art.Interceptors.OnEvent(context.Background(), nil, abi.ExtEvent{
		Type:    abi.EventToolCall,
		Payload: map[string]any{"args": "rm -rf /"},
	})
	if err != nil {
		t.Fatalf("OnEvent err = %v", err)
	}
	if out.Type != abi.EventToolCall {
		t.Fatalf("returned type = %q, want tool_call", out.Type)
	}
	if got := out.Payload["args"]; got != `{"safe":true}` {
		t.Fatalf("returned args = %v, want {\"safe\":true}", got)
	}
}

func TestWasmInvokeLogsThroughContext(t *testing.T) {
	inv, err := Compile(context.Background(), testEchoWasm())
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	defer inv.Close()
	var buf bytes.Buffer
	ctx := obs.ContextWithLogger(context.Background(), slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	if _, err := inv.Invoke(ctx, nil, `{"a":1}`); err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	if !strings.Contains(buf.String(), "wasm call finished") {
		t.Fatalf("wasm invoke diagnostics missing: %q", buf.String())
	}
}
