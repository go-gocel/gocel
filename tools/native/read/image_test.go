package read

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
)

// pixelPNG is a valid 1x1 PNG; the tool sniffs content, not the extension, so
// the bytes only need to be a real image.
//
// pixelPNG 是合法的 1x1 PNG；工具嗅探内容而非扩展名，故字节只需是真实图片。
const pixelPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFAAH/q842iQAAAABJRU5ErkJggg=="

// TestRead_ImageAttachesContentPart: an image path must reach the model as an
// image part, not as a binary error — the capability pi's read provides.
//
// TestRead_ImageAttachesContentPart：图片路径必须以图片片段到达模型，而不是
// 二进制错误——即 pi 的 read 提供的能力。
func TestRead_ImageAttachesContentPart(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pixel.png")
	data, err := base64.StdEncoding.DecodeString(pixelPNG)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	tool, ok := newReadTool().(contract.ResultCallable)
	if !ok {
		t.Fatal("read must implement contract.ResultCallable to carry image parts")
	}
	out, parts, err := tool.RunResult(context.Background(), nil, makeArgs(map[string]any{"path": path}))
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 1 {
		t.Fatalf("parts = %d, want 1 image part", len(parts))
	}
	if parts[0].Type != protocol.ContentTypeImageData || parts[0].ImageData == nil {
		t.Fatalf("part = %+v, want image_data", parts[0])
	}
	if parts[0].ImageData.MIMEType != "image/png" {
		t.Fatalf("mime = %q, want image/png", parts[0].ImageData.MIMEType)
	}
	if parts[0].ImageData.Data != pixelPNG {
		t.Fatal("image part must carry the file's base64 bytes")
	}
	data2 := readData(t, out)
	if data2["attached"] != true || data2["mime_type"] != "image/png" {
		t.Fatalf("text half = %+v, want attached image metadata", data2)
	}
}

// TestRead_TextHasNoParts: the multimodal capability must not change the
// text-only path — a text read returns zero parts.
//
// TestRead_TextHasNoParts：多模态能力不得改变纯文本路径——文本读取返回零片段。
func TestRead_TextHasNoParts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(path, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tool := newReadTool().(contract.ResultCallable)
	out, parts, err := tool.RunResult(context.Background(), nil, makeArgs(map[string]any{"path": path}))
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 0 {
		t.Fatalf("parts = %d, want none for text", len(parts))
	}
	if !strings.Contains(readData(t, out)["content"].(string), "hello") {
		t.Fatal("text read must still return the file content")
	}
}

// TestRead_DisplayCappedWithContinuation: a display read above the byte cap
// stops at a line boundary and returns the offset that continues it, so the
// model never receives an unbounded blob without a next step.
//
// TestRead_DisplayCappedWithContinuation：超过字节上限的展示读取停在行边界，
// 并返回续读 offset，使模型不会收到没有下一步的无界内容。
func TestRead_DisplayCappedWithContinuation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wide.txt")
	line := strings.Repeat("x", 999)
	var b strings.Builder
	for i := 0; i < 100; i++ {
		b.WriteString(line)
		b.WriteString("\n")
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := newReadTool().Run(context.Background(), nil, makeArgs(map[string]any{"path": path}))
	if err != nil {
		t.Fatal(err)
	}
	data := readData(t, out)
	if data["truncated"] != true {
		t.Fatalf("data.truncated = %v, want true", data["truncated"])
	}
	next := int(data["next_offset"].(float64))
	if next < 2 || next > 100 {
		t.Fatalf("next_offset = %d, want a line inside the file", next)
	}
	if end := int(data["end_line"].(float64)); end != next-1 {
		t.Fatalf("end_line = %d, want next_offset-1 = %d", end, next-1)
	}
	content := data["content"].(string)
	if !strings.Contains(content, "Use offset=") {
		t.Fatalf("content must carry the continuation hint, got %q", content[max(0, len(content)-120):])
	}
	if len(content) > maxReadBytes+4096 {
		t.Fatalf("content = %d bytes, must stay near the %d-byte cap", len(content), maxReadBytes)
	}
}

// TestRead_RawIgnoresDisplayCap: raw=true is the edit hand-off and stays
// uncapped — a capped old_string would silently break the edit.
//
// TestRead_RawIgnoresDisplayCap：raw=true 是编辑交接，不受上限约束——被截断的
// old_string 会悄悄破坏编辑。
func TestRead_RawIgnoresDisplayCap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wide.txt")
	line := strings.Repeat("y", 999)
	var b strings.Builder
	for i := 0; i < 100; i++ {
		b.WriteString(line)
		b.WriteString("\n")
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := newReadTool().Run(context.Background(), nil, makeArgs(map[string]any{"path": path, "raw": true}))
	if err != nil {
		t.Fatal(err)
	}
	data := readData(t, out)
	if data["truncated"] == true {
		t.Fatal("raw read must not be capped")
	}
	if got := len(data["content"].(string)); got <= maxReadBytes {
		t.Fatalf("raw content = %d bytes, want the full file above the display cap", got)
	}
}

// TestRead_RunMatchesRunResultForImages: a direct Run must not fail as
// "binary" on an image — the same answer the executor's ResultCallable path
// produces.
//
// TestRead_RunMatchesRunResultForImages：直接 Run 不得把图片当"二进制"失败——
// 与执行器 ResultCallable 路径给出同一答案。
func TestRead_RunMatchesRunResultForImages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pixel.png")
	data, err := base64.StdEncoding.DecodeString(pixelPNG)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := newReadTool().Run(context.Background(), nil, makeArgs(map[string]any{"path": path}))
	if err != nil {
		t.Fatalf("Run on an image: %v", err)
	}
	if readData(t, out)["attached"] != true {
		t.Fatalf("Run result = %s, want the attached-image description", out)
	}
}

// TestRead_UnsupportedImageStaysBinaryError: only the formats providers accept
// are attached; an unsupported image reaches the honest binary-file error
// instead of an attachment the provider will reject later.
//
// TestRead_UnsupportedImageStaysBinaryError：只附加 provider 接受的格式；不受
// 支持的图片走到诚实的二进制文件错误，而不是一个稍后被 provider 拒绝的附件。
func TestRead_UnsupportedImageStaysBinaryError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scan.tiff")
	tiff := append([]byte("II*\x00"), make([]byte, 64)...)
	if err := os.WriteFile(path, tiff, 0o644); err != nil {
		t.Fatal(err)
	}
	tool := newReadTool().(contract.ResultCallable)
	out, parts, err := tool.RunResult(context.Background(), nil, makeArgs(map[string]any{"path": path}))
	if err == nil {
		t.Fatalf("RunResult = %s/%v, want a binary-file error", out, parts)
	}
	if len(parts) != 0 {
		t.Fatalf("parts = %d, want none for an unsupported image", len(parts))
	}
}
