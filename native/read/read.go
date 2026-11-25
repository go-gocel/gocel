package read

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/ext"
	"github.com/go-gocel/gocel/ext/pathspec"
	"github.com/go-gocel/gocel/protocol"
)

// Provider is the tool provider that exposes the read ext.
// Provider 是提供 read 工具的工具提供者。

type Provider struct {
	tools []contract.Callable
}

// New creates a new read provider.
// New 创建新的 read 工具提供者。
func New() *Provider {
	p := &Provider{}
	p.tools = []contract.Callable{readCallable{Callable: ext.MustFromFunc((&readFileTool{}).call,
		ext.WithName("read"),
		ext.WithDescription("Read file contents. Set raw=true to get the exact text (no line-number gutter) for edit's old_string. Use symbol to read a specific function/type/method body. Use offset/limit for line ranges. Large files default to a skeleton; display reads are capped at 2000 lines/50KB with a continuation offset. Images (jpg, png, gif, webp, bmp) are attached as image content parts."),
		ext.WithEffects(protocol.EffectRead),
		ext.WithSource(protocol.HostGo),
	)}}
	return p
}

// Name returns the provider name (single-tool provider: registers unprefixed).
// Name 返回提供者名称（单工具提供者：注册时不加前缀）。
func (p *Provider) Name() string { return "read" }

// ListTools returns the tools provided by this provider.
// ListTools 返回该提供者提供的工具列表。
func (p *Provider) ListTools(_ context.Context) ([]contract.Callable, error) {
	return p.tools, nil
}

// readFileTool carries the read implementation; the tool surface itself is
// built by the standard functools API.
// readFileTool 承载读取实现；工具外观由规范 functools API 构建。
type readFileTool struct{}

// readCallable adds the optional multimodal capability to the standard tool:
// an image path is inlined as a protocol.ContentPart so the model receives the
// pixels, while text files keep the one text implementation below. Everything
// else (name, description, schema, meta) is delegated to the standard Func.
//
// Reference: pi's built-in read returns image attachments for
// jpg/png/gif/webp/bmp (core/tools/read.js). gocel exposes the same behaviour
// through the kernel's optional contract.ResultCallable capability instead of
// changing the Callable contract.
//
// readCallable 为标准工具补上可选的多模态能力：图片路径作为
// protocol.ContentPart 内联，使模型收到像素；文本文件仍走下方唯一的文本实现。
// 其余（名称、描述、schema、meta）委托给标准 Func。
//
// 参考：pi 的内置 read 对 jpg/png/gif/webp/bmp 返回图片附件
// （core/tools/read.js）。gocel 经内核可选能力 contract.ResultCallable 暴露同一
// 行为，而不改 Callable 契约。
type readCallable struct {
	contract.Callable
}

// Run delegates to RunResult so a direct caller (not the executor's
// ResultCallable path) sees the same answer as the model: an image read
// succeeds with the attachment description instead of failing as binary.
//
// Run 委托给 RunResult，使直接调用方（非执行器的 ResultCallable 路径）与模型
// 得到同一答案：图片读取成功并附带附件说明，而不是按二进制文件失败。
func (c readCallable) Run(ctx context.Context, env contract.RunContext, argsJSON string) (string, error) {
	out, _, err := c.RunResult(ctx, env, argsJSON)
	return out, err
}

// RunResult returns the text result plus an image part when the path is an
// image. The image branch reads the file once here; every other path is
// delegated to the standard Run so there is a single text implementation.
//
// RunResult 在路径为图片时返回文本结果与图片片段。图片分支在此只读一次文件；
// 其他路径委托给标准 Run，保持文本实现唯一。
func (c readCallable) RunResult(ctx context.Context, env contract.RunContext, argsJSON string) (string, []protocol.ContentPart, error) {
	var args readArgs
	if err := json.Unmarshal([]byte(argsJSON), &args); err == nil && args.Path != "" {
		p, err := pathspec.Resolve(env, args.Path)
		if err == nil {
			if mime := imageMIME(p); mime != "" {
				return readImage(p, mime)
			}
		}
	}
	out, err := c.Callable.Run(ctx, env, argsJSON)
	return out, nil, err
}

// readArgs holds the input parameters for the read tool; the schema is
// derived from the tags.
// readArgs 是 read 工具的入参；schema 由 tag 自动推导。
type readArgs struct {
	Path   string `json:"path" description:"Path to the file to read"`
	Symbol string `json:"symbol,omitempty" description:"Function/type/method name to extract body (e.g. \"handleRequest\", \"Config\")"`
	Offset int    `json:"offset,omitempty" description:"Starting line number (1-based). Omit to read from beginning."`
	Limit  int    `json:"limit,omitempty" description:"Max lines to read. Omit for full file or skeleton."`
	Force  bool   `json:"force,omitempty" description:"Force full file read even for large files (bypass skeleton)"`
	Raw    bool   `json:"raw,omitempty" description:"Return exact text without line-number prefixes, suitable for edit's old_string (default false)"`
}

// call reads the file described by the given args and returns its contents.
// call 根据给定的参数读取文件并返回其内容。
func (t *readFileTool) call(ctx context.Context, env contract.RunContext, args readArgs) (string, error) {
	if args.Path == "" {
		return "", fmt.Errorf("read: path is required")
	}
	p, err := pathspec.Resolve(env, args.Path)
	if err != nil {
		return "", err
	}
	args.Path = p
	lines, raw, totalLines, err := validateAndReadFile(args.Path)
	if err != nil {
		return "", err
	}
	if args.Raw {
		return t.readRaw(args, lines, raw, totalLines)
	}
	return t.readDisplay(args, lines, totalLines)
}

// readDisplay renders the human/LLM view: a symbol body, a line range, a
// skeleton for large files, or the full file.
//
// readDisplay 渲染给人/LLM 看的视图：符号体、行区间、大文件骨架或全文。
func (t *readFileTool) readDisplay(args readArgs, lines []string, totalLines int) (string, error) {
	if args.Symbol != "" {
		start, end, err := symbolRange(args.Path, args.Symbol, lines)
		if err != nil {
			return "", err
		}
		content := renderSection(args.Path, start, end-start+1, lines, totalLines)
		if content.truncated {
			end = content.nextOffset - 1
		}
		return formatReadResult(args.Path, content.content, totalLines, start, end, false, false, content.truncated, content.nextOffset), nil
	}
	isSkeleton := args.Offset <= 0 && args.Limit <= 0 && totalLines > skeletonThreshold && !args.Force
	r := formatFileOutput(args.Path, args.Offset, args.Limit, args.Force, lines, totalLines)
	start, end := sectionBounds(args.Offset, args.Limit, totalLines)
	if r.truncated {
		end = r.nextOffset - 1
	}
	return formatReadResult(args.Path, r.content, totalLines, start, end, isSkeleton, false, r.truncated, r.nextOffset), nil
}

// readRaw returns the exact text for the requested range without the
// line-number gutter, so the caller can feed edit's old_string verbatim —
// the read→edit hand-off never depends on the model stripping a prefix.
//
// readRaw 返回请求区间的精确文本，不带行号前缀，调用方可直接把它作为
// edit 的 old_string——read→edit 交接不依赖模型去除前缀。
func (t *readFileTool) readRaw(args readArgs, lines []string, raw string, totalLines int) (string, error) {
	if args.Symbol != "" {
		start, end, err := symbolRange(args.Path, args.Symbol, lines)
		if err != nil {
			return "", err
		}
		return formatReadResult(args.Path, joinLines(lines, raw, start, end), totalLines, start, end, false, true, false, 0), nil
	}
	start, end := sectionBounds(args.Offset, args.Limit, totalLines)
	content := raw
	if args.Offset > 0 || args.Limit > 0 {
		content = joinLines(lines, raw, start, end)
	}
	return formatReadResult(args.Path, content, totalLines, start, end, false, true, false, 0), nil
}

// AllCallables returns all tools in this package.
// AllCallables 返回本包的全部工具。
func AllCallables() []contract.Callable {
	tools, _ := New().ListTools(context.Background())
	return tools
}

// Ext returns the read capability as a native extension under its bare name.
// Ext 将 read 能力作为原生扩展以裸名返回。
func Ext() contract.Extension {
	return contract.NewExtension(New().Name(), AllCallables(), nil)
}
