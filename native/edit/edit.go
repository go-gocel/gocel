package edit

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/ext"
	"github.com/go-gocel/gocel/ext/pathspec"
	"github.com/go-gocel/gocel/protocol"
	"github.com/go-gocel/gocel/toolutil"
)

// Provider supplies the file-editing ext.
//
// Provider 提供文件编辑工具。

type Provider struct {
	tools []contract.Callable
}

// New creates an edit provider.
//
// New 创建编辑文件 provider。
func New() *Provider {
	p := &Provider{}
	p.tools = []contract.Callable{ext.MustFromFunc(p.call,
		ext.WithName("edit"),
		ext.WithDescription("Edit a file by replacing exact strings. Pass edits[] to apply several disjoint replacements in one call; each is matched against the original file, must be unique, and must not overlap another edit. Or pass old_string/new_string (optionally replace_all) for one replacement. Get old_string from read with raw=true; pass expect_version from that read to reject edits of files changed since (stale version)."),
		ext.WithEffects(protocol.EffectWrite),
		ext.WithSource(protocol.HostGo),
	)}
	return p
}

// Name returns the provider name (single-tool provider: registers unprefixed).
// Name 返回提供者名称（单工具提供者：注册时不加前缀）。
func (p *Provider) Name() string { return "edit" }

// ListTools returns the provider's tools.
//
// ListTools 返回该 provider 提供的工具列表。
func (p *Provider) ListTools(_ context.Context) ([]contract.Callable, error) {
	return p.tools, nil
}

// editArgs is the edit tool's input: the schema is derived from the tags.
//
// Reference: pi's built-in edit takes a list of disjoint replacements matched
// against the original file (core/tools/edit.js). gocel exposes the same
// batch form as edits[] while keeping the single-edit fields so existing
// callers do not break; the version guard and replace_all are gocel additions
// pi does not have.
//
// editArgs 是 edit 工具的入参：schema 由 tag 自动推导。
//
// 参考：pi 的内置 edit 接收一组不重叠、各自匹配原始文件的替换
// （core/tools/edit.js）。gocel 以 edits[] 暴露同一批量形式，同时保留单编辑
// 字段使既有调用方不破；版本守卫与 replace_all 是 gocel 自有、pi 没有的能力。
type editArgs struct {
	Path string `json:"path" description:"Path to the file to edit"`
	// Edits is the batch form: every edit is matched against the original
	// file and must be unique and non-overlapping.
	Edits []editOp `json:"edits,omitempty" description:"One or more targeted replacements. Each is matched against the original file (not incrementally), must be unique, and must not overlap another edit. Provide this OR old_string/new_string, never both."`
	// OldString/NewString/ReplaceAll are the single-edit form.
	OldString     string `json:"old_string,omitempty" description:"Single exact text to replace (byte-for-byte, including indentation). Omit when passing edits."`
	NewString     string `json:"new_string,omitempty" description:"Replacement for old_string (may be empty to delete it). Omit when passing edits."`
	ReplaceAll    bool   `json:"replace_all,omitempty" description:"Replace every occurrence of old_string rather than requiring it to be unique (single-edit form only)."`
	ExpectVersion string `json:"expect_version,omitempty" description:"Version fingerprint from a prior read of this path. When set, the edit is rejected if the file changed since that read (stale version)."`
}

// editOp is one replacement in the batch form.
//
// editOp 是批量形式中的一个替换。
type editOp struct {
	OldString string `json:"old_string" description:"Exact text to replace (must match the file byte-for-byte, including indentation)"`
	NewString string `json:"new_string" description:"Replacement text (may be empty to delete old_string)"`
}

// call applies the requested replacements, honoring the uniqueness,
// non-overlap, and version guards.
//
// call 应用请求的替换，并遵循唯一性、不重叠与版本守卫。
func (p *Provider) call(ctx context.Context, env contract.RunContext, args editArgs) (string, error) {
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	default:
	}

	if env != nil && env.Workspace() != nil && !env.Workspace().Caps().Write {
		return "", fmt.Errorf("%w: edit", contract.ErrCapability)
	}

	if args.Path == "" {
		return "", fmt.Errorf("edit: path is required")
	}
	ops, replaceAll, err := normalizeEdits(args)
	if err != nil {
		return "", err
	}
	abs, err := pathspec.Resolve(env, args.Path)
	if err != nil {
		return "", err
	}
	args.Path = abs

	// Serialize observe-then-mutate per path (the same window pi guards with
	// withFileMutationQueue in core/tools/file-mutation-queue.ts): a concurrent
	// writer must not slip between the version check and the write.
	//
	// 按路径串行化"观察后变更"（pi 用 core/tools/file-mutation-queue.ts 的
	// withFileMutationQueue 守护同一窗口）：并发写者不得插入版本校验与写入之间。
	unlock := toolutil.LockFile(abs)
	defer unlock()

	// Version guard before any mutation (DSH fs-observation-policy): a stale
	// expectation rejects the edit, never applies it blind.
	if args.ExpectVersion != "" {
		if err := toolutil.CheckVersion(args.Path, args.ExpectVersion); err != nil {
			return "", err
		}
	}

	content, err := readTextFile(args.Path)
	if err != nil {
		return "", err
	}
	updated, replaced, firstIdx, err := applyEdits(content, ops, replaceAll)
	if err != nil {
		return "", err
	}

	perm := toolutil.FilePerm(args.Path, toolutil.DefaultPerm())
	if err := toolutil.WriteFileAtomic(args.Path, []byte(updated), perm); err != nil {
		return "", fmt.Errorf("edit: write: %w", err)
	}

	// Line of the first replacement: lets the caller read back a small range
	// instead of the whole file.
	line := 1 + strings.Count(content[:firstIdx], "\n")
	data := map[string]any{
		"path":         args.Path,
		"replacements": replaced,
		"line":         line,
	}
	if len(ops) > 1 {
		data["edits"] = len(ops)
	}
	if v, err := toolutil.FileVersion(args.Path); err == nil {
		data["version"] = v
	}
	return toolutil.FormatResult(fmt.Sprintf("edited %s (%d replacement(s) at line %d)", args.Path, replaced, line), data), nil
}

// normalizeEdits resolves the two accepted input forms into one edit list and
// rejects mixing them: a call that names both edits and old_string has no
// single intended meaning.
//
// normalizeEdits 把两种可接受输入形式归一为一个编辑列表，并拒绝混用：同时给出
// edits 与 old_string 的调用没有唯一意图。
func normalizeEdits(args editArgs) ([]editOp, bool, error) {
	if len(args.Edits) > 0 {
		if args.OldString != "" || args.NewString != "" || args.ReplaceAll {
			return nil, false, fmt.Errorf("edit: provide either edits or old_string/new_string (with replace_all), not both")
		}
		return args.Edits, false, nil
	}
	if args.OldString == "" {
		return nil, false, fmt.Errorf("edit: old_string is required (or pass edits)")
	}
	return []editOp{{OldString: args.OldString, NewString: args.NewString}}, args.ReplaceAll, nil
}

// readTextFile reads the file, naming the create-with-write path when the
// file is absent.
//
// readTextFile 读取文件；文件缺失时指明应改用 write 创建。
func readTextFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("edit: file %q not found; use write to create it", path)
		}
		return "", fmt.Errorf("edit: read: %w", err)
	}
	return string(data), nil
}

// editSpan is one resolved replacement in the original content.
//
// editSpan 是原始内容中一个已解析的替换。
type editSpan struct {
	start int
	end   int
	text  string
}

// applyEdits resolves and applies the replacements. Each edit is located in
// the original content, so one edit cannot shift another's match; overlaps
// and ambiguous matches are rejected instead of guessed.
//
// Reference: pi applies its edits[] against the original content too and
// rejects overlaps (core/tools/edit.js). CRLF handling follows pi's
// normalization: a model that writes "\n" still matches a CRLF file, and the
// inserted text keeps the file's line endings.
//
// applyEdits 解析并应用替换。每个编辑都在原始内容中定位，故一个编辑不会移动
// 另一个的匹配；重叠与歧义匹配一律拒绝，绝不猜测。
//
// 参考：pi 同样在原始内容上应用 edits[] 并拒绝重叠（core/tools/edit.js）。
// 换行处理沿用 pi 的归一：模型写 "\n" 仍能匹配 CRLF 文件，插入文本保持文件的
// 行尾风格。
func applyEdits(content string, ops []editOp, replaceAll bool) (string, int, int, error) {
	if replaceAll {
		if ops[0].OldString == ops[0].NewString {
			return "", 0, 0, fmt.Errorf("edit: old_string and new_string are identical; nothing to change")
		}
		idx, count, old, repl := locate(content, ops[0])
		if count == 0 {
			return "", 0, 0, fmt.Errorf("edit: old_string not found in file")
		}
		return strings.ReplaceAll(content, old, repl), count, idx, nil
	}

	spans, err := resolveSpans(content, ops)
	if err != nil {
		return "", 0, 0, err
	}
	var b strings.Builder
	prev := 0
	for _, s := range spans {
		b.WriteString(content[prev:s.start])
		b.WriteString(s.text)
		prev = s.end
	}
	b.WriteString(content[prev:])
	return b.String(), len(spans), spans[0].start, nil
}

// resolveSpans locates every edit in the original content, verifies each is
// unique, and sorts them into a non-overlapping plan.
//
// resolveSpans 在原始内容中定位每个编辑，校验其唯一性，并排序为不重叠的计划。
func resolveSpans(content string, ops []editOp) ([]editSpan, error) {
	spans := make([]editSpan, 0, len(ops))
	for i, op := range ops {
		if op.OldString == "" {
			return nil, fmt.Errorf("edit: edits[%d].old_string is empty", i)
		}
		if op.OldString == op.NewString {
			return nil, fmt.Errorf("edit: edits[%d] old_string and new_string are identical; nothing to change", i)
		}
		idx, count, old, repl := locate(content, op)
		if count == 0 {
			return nil, fmt.Errorf("edit: old_string not found in file (edits[%d])", i)
		}
		if count > 1 {
			return nil, fmt.Errorf("edit: old_string occurs %d times (edits[%d]); include more surrounding context to make it unique, or use the single-edit form with replace_all=true to replace every occurrence", count, i)
		}
		spans = append(spans, editSpan{start: idx, end: idx + len(old), text: repl})
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	for i := 1; i < len(spans); i++ {
		if spans[i].start < spans[i-1].end {
			return nil, fmt.Errorf("edit: edits overlap at byte %d; merge them into one edit", spans[i].start)
		}
	}
	return spans, nil
}

// locate finds one edit's old_string in content, returning its byte offset,
// occurrence count, the matched text, and the replacement text. When the
// literal is absent but the file uses CRLF, the LF form is retried with CRLF
// so a model that only ever emits "\n" can still edit Windows files; the
// replacement is converted to the file's convention in that case.
//
// locate 在 content 中查找一个编辑的 old_string，返回字节偏移、出现次数、实际
// 匹配文本与替换文本。字面量缺失但文件使用 CRLF 时，用 CRLF 形式重试，使只输出
// "\n" 的模型仍能编辑 Windows 文件；此时替换文本也转换为文件的行尾约定。
func locate(content string, op editOp) (int, int, string, string) {
	idx, count := strings.Index(content, op.OldString), strings.Count(content, op.OldString)
	if count > 0 {
		return idx, count, op.OldString, op.NewString
	}
	if !strings.Contains(content, "\r\n") || strings.Contains(op.OldString, "\r") {
		return -1, 0, op.OldString, op.NewString
	}
	crlf := strings.ReplaceAll(op.OldString, "\n", "\r\n")
	idx = strings.Index(content, crlf)
	if idx < 0 {
		return -1, 0, crlf, op.NewString
	}
	repl := strings.ReplaceAll(strings.ReplaceAll(op.NewString, "\r\n", "\n"), "\n", "\r\n")
	return idx, strings.Count(content, crlf), crlf, repl
}

// AllCallables returns all tools in this package.
//
// AllCallables 返回本包的全部工具。
func AllCallables() []contract.Callable {
	tools, _ := New().ListTools(context.Background())
	return tools
}

// Ext returns the edit capability as a native extension under its bare name.
// Ext 将 edit 能力作为原生扩展以裸名返回。
func Ext() contract.Extension {
	return contract.NewExtension(New().Name(), AllCallables(), nil)
}
