// Package callable builds the model-callable tools an extension exposes: it
// wraps a plain Go function as a Callable, reads its signature, and
// derives the JSON Schema the model sees.
//
// One Func is one tool. Everything about a tool that the framework does not
// itself need is expressed through Option, so an author attribute and a
// consumer behaviour setting share a single, equal-rights slot.
//
// Package callable 构建扩展暴露的模型可调用工具：把普通 Go 函数包装成
// Callable，读取其签名，并推导模型看到的 JSON Schema。
//
// 一个 Func 是一个工具。框架本身不需要的工具属性全部经 Option 表达，使作者属性
// 与使用者行为配置共用单一、同权的插槽。
package callable

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/obs"
	"log/slog"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/go-gocel/gocel/internal/toolkit/funcspec"
	"github.com/go-gocel/gocel/workspace/pathspec"
)

type Func struct {
	name        string
	description string
	fn          any

	fnValue      reflect.Value
	fnType       reflect.Type
	argSpecs     []argSpec
	hasResult    bool
	resultIsStr  bool
	singleStruct bool

	schema     map[string]any
	schemaOnce sync.Once

	kind      extension.ToolKind
	resolvers map[admission.Effect]ResourceFunc
	source    extension.Host
	effects   []admission.Effect
	timeout   int64
}

type argSpec struct {
	Name        string
	Type        reflect.Type
	IsStruct    bool
	Required    bool
	Description string
}

// Option configures a Func created via FromFunc / MustFromFunc.
//
// Option 是通过 FromFunc / MustFromFunc 创建 Func 时的配置选项函数。
type Option func(*funcCfg)

type funcCfg struct {
	name        string
	description string
	argNames    []string
	argDescs    []string
	kind        extension.ToolKind
	source      extension.Host
	effects     []admission.Effect
	resolvers   map[admission.Effect]ResourceFunc
	timeout     int64
}

// WithName sets the tool's name. If not set, the function name is used.
//
// WithName 设置工具名称。未设置时使用函数名称。
func WithName(name string) Option {
	return func(c *funcCfg) { c.name = name }
}

// WithDescription sets the tool's description that will be sent to the LLM.
//
// WithDescription 设置工具描述，该描述会发送给 LLM 用于理解工具用途。
func WithDescription(desc string) Option {
	return func(c *funcCfg) { c.description = desc }
}

// WithArgNames sets custom argument names for the tool schema.
//
// WithArgNames 设置工具参数的自定义名称。
func WithArgNames(names ...string) Option {
	return func(c *funcCfg) { c.argNames = names }
}

// WithArgDescs sets custom argument descriptions for the tool schema.
//
// WithArgDescs 设置工具参数的自定义描述。
func WithArgDescs(descs ...string) Option {
	return func(c *funcCfg) { c.argDescs = descs }
}

// WithKind sets the tool kind classification.
//
// WithKind 设置工具的分类类型。
func WithKind(kind extension.ToolKind) Option {
	return func(c *funcCfg) { c.kind = kind }
}

// WithSource sets the tool source identifier.
//
// WithSource 设置工具的来源标识。
func WithSource(source extension.Host) Option {
	return func(c *funcCfg) { c.source = source }
}

// WithEffects declares the tool's side-effect classes for the
// permission stack (extension.ToolMeta.Effects). Absent declarations keep the
// fail-closed conservative default (write + exec) — read-only tools MUST
// declare at least EffectRead.
//
// WithEffects 为权限栈声明工具的副作用类别（extension.ToolMeta.Effects）。
// 未声明时保持 fail-closed 保守默认（写 + 执行）——只读工具必须至少声明
// EffectRead。
func WithEffects(effects ...admission.Effect) Option {
	return func(c *funcCfg) { c.effects = append([]admission.Effect(nil), effects...) }
}

// ResourceFunc resolves the resource one effect of a call falls on, from the
// call's arguments against the run's workspace. Returning nil means the
// effect has no addressable target for this call.
//
// ResourceFunc 按运行的 workspace 从调用参数解析某项作用所落的资源。返回 nil 表示
// 本次调用中该作用没有可寻址目标。
type ResourceFunc func(ctx context.Context, env extension.Run, argsJSON string) (admission.Resource, error)

// WithEffect declares one side-effect class together with the resource it
// falls on. The permission system judges an effect and its resource as one
// request, so a tool that writes a file names the file here. WithEffect
// adds to the effect list just as WithEffects does; the two may be mixed.
//
// WithEffect 声明一项副作用类别及其所落的资源。权限系统把作用与其资源作为一个请求
// 裁判，故写文件的工具在此指明文件。WithEffect 与 WithEffects 一样追加到 effect 列表，
// 二者可混用。
func WithEffect(effect admission.Effect, resolve ResourceFunc) Option {
	return func(c *funcCfg) {
		c.effects = append(c.effects, effect)
		if c.resolvers == nil {
			c.resolvers = map[admission.Effect]ResourceFunc{}
		}
		c.resolvers[effect] = resolve
	}
}

// ResolveResource implements ResourceResolver: the resource the
// given effect falls on for this call, or nil when the tool declared no
// resolver for the effect.
//
// ResolveResource 实现 ResourceResolver：本次调用中给定作用所落的资源；
// 工具未为该作用声明解析器时返回 nil。
func (t *Func) ResolveResource(ctx context.Context, env extension.Run, effect admission.Effect, argsJSON string) (admission.Resource, error) {
	if t == nil {
		return nil, nil
	}
	resolve, ok := t.resolvers[effect]
	if !ok || resolve == nil {
		return nil, nil
	}
	return resolve(ctx, env, argsJSON)
}

var _ extension.ResourceResolver = (*Func)(nil)

// WithTimeout declares the tool's cooperative execution budget in
// milliseconds (extension.ToolMeta.TimeoutMs). The executor enforces the
// deadline per call while tools run concurrently; a timed-out call
// surfaces as a structured TOOL_TIMEOUT error. Only signal-forwarding
// tools should declare a budget — a tool that ignores context
// cancellation will not stop on timeout.
//
// WithTimeout 声明工具的协作式执行预算（毫秒，
// extension.ToolMeta.TimeoutMs）。执行器在工具并发执行时为每次调用强制
// 截止时间；超时调用以结构化 TOOL_TIMEOUT 错误了结。只有转发信号的
// 工具应声明预算——忽略 context 取消的工具不会在超时后停止。
func WithTimeout(timeoutMs int64) Option {
	return func(c *funcCfg) { c.timeout = timeoutMs }
}

// FromFunc 从任意 Go 函数构造 Func。
//
// 函数签名约束：
//   - 第一个参数必须是 context.Context
//   - 返回值可选：error、单个值、(T, error)
//   - 支持变参函数（自动映射为 JSON 数组）
//   - 支持单 struct 参数（自动展平为 JSON 属性）
//
// FromFunc constructs a Func from any Go function.
//
//	add, _ := tool.FromFunc(func(ctx context.Context, a, b int) int { return a + b })
//	add, _ := tool.FromFunc(func(ctx context.Context, req AddRequest) (AddResponse, error) { ... })
func FromFunc(fn any, opts ...Option) (*Func, error) {
	cfg := &funcCfg{}
	for _, o := range opts {
		o(cfg)
	}

	fv := reflect.ValueOf(fn)
	ft := fv.Type()

	if ft.Kind() != reflect.Func {
		return nil, fmt.Errorf("tool: expected function, got %T", fn)
	}

	ftool := &Func{
		fn:          fn,
		fnValue:     fv,
		fnType:      ft,
		name:        cfg.name,
		description: cfg.description,
		kind:        cfg.kind,
		source:      cfg.source,
		effects:     cfg.effects,
		resolvers:   cfg.resolvers,
		timeout:     cfg.timeout,
	}

	if ftool.name == "" {
		ftool.name = extractFuncName(fv)
	}
	if ftool.kind == "" {
		ftool.kind = extension.ToolKindFunction
	}

	numIn := ft.NumIn()
	if numIn < 2 || ft.In(0) != contextType {
		return nil, fmt.Errorf("tool: first parameter must be context.Context and second must be extension.Run")
	}
	if ft.In(1) != runContextType {
		return nil, fmt.Errorf("tool: second parameter must be extension.Run, got %s", ft.In(1))
	}
	paramStart := 2

	params := numIn - paramStart
	if params == 1 {
		argType := ft.In(paramStart)
		if argType.Kind() == reflect.Struct || (argType.Kind() == reflect.Ptr && argType.Elem().Kind() == reflect.Struct) {
			ftool.singleStruct = true
		}
	}

	ftool.argSpecs = make([]argSpec, 0, params)
	for i := 0; i < params; i++ {
		argType := ft.In(paramStart + i)
		spec := argSpec{
			Type:     argType,
			Required: true,
		}

		if ftool.singleStruct {
			spec.IsStruct = true
			spec.Name = "input"
		} else {
			if i < len(cfg.argNames) {
				spec.Name = cfg.argNames[i]
			} else {
				spec.Name = fmt.Sprintf("arg%d", i)
			}
			if i < len(cfg.argDescs) {
				spec.Description = cfg.argDescs[i]
			}
		}
		ftool.argSpecs = append(ftool.argSpecs, spec)
	}

	switch ft.NumOut() {
	case 0:
		ftool.hasResult = false
	case 1:
		if ft.Out(0).Implements(errorType) {
			ftool.hasResult = false
		} else {
			ftool.hasResult = true
			ftool.resultIsStr = ft.Out(0).Kind() == reflect.String
		}
	case 2:
		ftool.hasResult = true
		ftool.resultIsStr = ft.Out(0).Kind() == reflect.String
		if !ft.Out(1).Implements(errorType) {
			return nil, fmt.Errorf("tool: second return value must be error")
		}
	default:
		return nil, fmt.Errorf("tool: function must return (result, error), (string, error), or error")
	}

	return ftool, nil
}

// MustFromFunc 类似 FromFunc，失败时 panic。
//
// MustFromFunc is like FromFunc but panics on failure.
func MustFromFunc(fn any, opts ...Option) *Func {
	t, err := FromFunc(fn, opts...)
	if err != nil {
		panic(err)
	}
	return t
}

// Name returns the tool's name.
// Name 返回工具名称。
func (t *Func) Name() string { return t.name }

// Description returns the tool's description sent to the LLM.
// Description 返回发送给 LLM 的工具描述。
func (t *Func) Description() string { return t.description }

// cloneMap returns a shallow copy of a map[string]any (nil in → nil out).
// cloneMap 返回 map[string]any 的浅拷贝（入 nil 则出 nil）。
func cloneMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	clone := make(map[string]any, len(m))
	for k, v := range m {
		clone[k] = v
	}
	return clone
}

// Schema returns the inferred JSON Schema for the tool arguments,
// building it lazily on first call; the returned map is a copy.
// Schema 返回工具参数的推断 JSON Schema，首次调用时惰性构建；返回的
// map 是副本。
func (t *Func) Schema() map[string]any {
	t.schemaOnce.Do(func() {
		t.schema = t.buildSchema()
	})
	return cloneMap(t.schema)
}

// Run invokes the wrapped Go function with the JSON arguments and
// returns the formatted result.
// Run 使用 JSON 参数调用被包装的 Go 函数，并返回格式化后的结果。
func (t *Func) Run(ctx context.Context, env extension.Run, argsJSON string) (out string, err error) {
	start := time.Now()
	l := obs.FromContext(ctx)
	obs.Log(l, ctx, slog.LevelDebug, "tool func invoke started",
		slog.Any(obs.KeyTool, t.name),
		slog.Int("args_bytes", len(argsJSON)))
	defer func() {
		attrs := []slog.Attr{
			slog.Any(obs.KeyTool, t.name),
			slog.Int("args_bytes", len(argsJSON)),
			slog.Int(obs.KeyResultBytes, len(out)),
			obs.Duration(start),
		}
		attrs = append(attrs, obs.Err(err)...)
		if err != nil {
			obs.Log(l, ctx, slog.LevelWarn, "tool func invoke failed", attrs...)
		} else {
			obs.Log(l, ctx, slog.LevelDebug, "tool func invoke finished", attrs...)
		}
	}()
	callArgs := make([]reflect.Value, 0, 2+len(t.argSpecs))
	callArgs = append(callArgs, reflect.ValueOf(ctx), runContextValue(env))

	if len(t.argSpecs) == 0 {
		return t.callAndExtract(callArgs)
	}

	if t.singleStruct {
		return t.runWithStruct(argsJSON, callArgs)
	}

	return t.runWithMultiArgs(argsJSON, callArgs)
}

// runContextValue returns a reflect value for env that is safe to Call even when env
// is a nil interface (a bare call outside a run, e.g. in a tool unit test).
// reflect.ValueOf(nil) is the zero Value and panics under Call; reflect.Zero of
// the interface type yields a typed nil the function receives as env == nil.
//
// runContextValue 返回可安全用于 Call 的 env 反射值，即使 env 是 nil 接口（运行外的
// 裸调用，如工具单测）。reflect.ValueOf(nil) 是零值、在 Call 下 panic；对接口
// 类型取 reflect.Zero 得到函数接收为 env == nil 的带类型 nil。
func runContextValue(env extension.Run) reflect.Value {
	v := reflect.ValueOf(env)
	if !v.IsValid() {
		return reflect.Zero(runContextType)
	}
	return v
}

// Meta returns the tool metadata (kind, source, effects, timeout).
// Meta 返回工具元数据（类型、来源、副作用、超时）。
func (t *Func) Meta() extension.ToolMeta {
	return extension.ToolMeta{
		Kind:      t.kind,
		Source:    t.source,
		Effects:   t.effects,
		TimeoutMs: t.timeout,
	}
}

func (t *Func) runWithStruct(argsJSON string, callArgs []reflect.Value) (string, error) {
	spec := t.argSpecs[0]
	structType := spec.Type

	if structType.Kind() == reflect.Ptr {
		structType = structType.Elem()
	}

	ptr := reflect.New(structType)
	ptrIface := ptr.Interface()

	if argsJSON != "" && argsJSON != "{}" {
		if err := json.Unmarshal([]byte(argsJSON), ptrIface); err != nil {
			return "", fmt.Errorf("tool %q: unmarshal args: %w", t.name, err)
		}
	}

	if spec.Type.Kind() == reflect.Ptr {
		callArgs = append(callArgs, ptr)
	} else {
		callArgs = append(callArgs, ptr.Elem())
	}

	return t.callAndExtract(callArgs)
}

func (t *Func) runWithMultiArgs(argsJSON string, callArgs []reflect.Value) (string, error) {
	var rawMap map[string]json.RawMessage
	if argsJSON != "" && argsJSON != "{}" {
		if err := json.Unmarshal([]byte(argsJSON), &rawMap); err != nil {
			return "", fmt.Errorf("tool %q: unmarshal args: %w", t.name, err)
		}
	}

	// Required arguments must be present as non-null values — empty or
	// absent arguments fail here, never silently zero-fill.
	for _, spec := range t.argSpecs {
		if !spec.Required || spec.IsStruct {
			continue
		}
		raw, exists := rawMap[spec.Name]
		if !exists || string(raw) == "null" {
			return "", fmt.Errorf("tool %q: missing required argument %q", t.name, spec.Name)
		}
	}

	for _, spec := range t.argSpecs {
		argValue, err := t.convertArg(rawMap, spec)
		if err != nil {
			return "", fmt.Errorf("tool %q: arg %q: %w", t.name, spec.Name, err)
		}
		callArgs = append(callArgs, argValue)
	}

	return t.callAndExtract(callArgs)
}

func (t *Func) convertArg(rawMap map[string]json.RawMessage, spec argSpec) (reflect.Value, error) {
	// Required enforcement happens once, upstream in runWithMultiArgs;
	// this helper only converts present, non-null values.
	raw, exists := rawMap[spec.Name]
	if !exists || string(raw) == "null" {
		return reflect.Zero(spec.Type), nil
	}

	ptr := reflect.New(spec.Type)
	if err := json.Unmarshal(raw, ptr.Interface()); err != nil {
		return reflect.Zero(spec.Type), fmt.Errorf("unmarshal: %w", err)
	}

	return ptr.Elem(), nil
}

func (t *Func) callAndExtract(callArgs []reflect.Value) (string, error) {
	var results []reflect.Value
	if t.fnType.IsVariadic() {
		results = t.fnValue.CallSlice(callArgs)
	} else {
		results = t.fnValue.Call(callArgs)
	}

	if !t.hasResult {
		if len(results) == 1 {
			if err, ok := results[0].Interface().(error); ok {
				return "", err
			}
		}
		return "", nil
	}

	switch len(results) {
	case 1:
		return formatResult(results[0])
	case 2:
		if err, ok := results[1].Interface().(error); ok && err != nil {
			return "", err
		}
		return formatResult(results[0])
	default:
		return "", fmt.Errorf("tool: unexpected return count")
	}
}

func formatResult(v reflect.Value) (string, error) {
	if v.Kind() == reflect.String {
		return v.String(), nil
	}

	data, err := json.Marshal(v.Interface())
	if err != nil {
		return "", fmt.Errorf("tool: marshal result: %w", err)
	}
	return string(data), nil
}

// buildSchema derives the argument schema for this Func. Inference itself
// lives in funcspec; this method only decides which shape to ask for.
//
// buildSchema 推导本 Func 的参数 schema。推导本身位于 funcspec；本方法只决定
// 请求哪种形态。
func (t *Func) buildSchema() map[string]any {
	if len(t.argSpecs) == 0 {
		return map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		}
	}

	if t.singleStruct {
		return funcspec.StructSchema(t.argSpecs[0].Type, make(map[reflect.Type]bool))
	}

	seen := make(map[reflect.Type]bool)
	properties := make(map[string]any)
	required := make([]any, 0)

	for _, spec := range t.argSpecs {
		propSchema := funcspec.TypeSchema(spec.Type, seen)
		if spec.Description != "" {
			propSchema["description"] = spec.Description
		}
		properties[spec.Name] = propSchema
		if spec.Required {
			required = append(required, spec.Name)
		}
	}

	return map[string]any{
		"type":       "object",
		"properties": properties,
		"required":   required,
	}
}

var (
	contextType    = reflect.TypeOf((*context.Context)(nil)).Elem()
	runContextType = reflect.TypeOf((*extension.Run)(nil)).Elem()
	errorType      = reflect.TypeOf((*error)(nil)).Elem()
)

// extractFuncName returns the Go function's short name, or a placeholder when
// reflection cannot name it.
// extractFuncName 返回 Go 函数的短名；反射无法取名时返回占位名。
func extractFuncName(fn reflect.Value) string {
	if fn.Kind() == reflect.Func {
		if f := runtime.FuncForPC(fn.Pointer()); f != nil {
			name := f.Name()
			if idx := strings.LastIndex(name, "."); idx >= 0 {
				name = name[idx+1:]
			}
			return name
		}
	}
	return "unnamed_tool"
}

// PathFromArg returns a ResourceFunc that reads the string field name from
// the call's JSON arguments and resolves it against the run's workspace. It
// is the resolver every file-editing tool needs; the framework convention
// is that such a tool names its target field "path".
//
// PathFromArg 返回一个 ResourceFunc：从调用的 JSON 参数读字符串字段 name，并按运行的
// workspace 解析。它是每个编辑文件的工具都需要的解析器；框架约定此类工具把目标字段
// 命名为 "path"。
func PathFromArg(name string) ResourceFunc {
	return func(ctx context.Context, env extension.Run, argsJSON string) (admission.Resource, error) {
		var args map[string]json.RawMessage
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			return nil, fmt.Errorf("resolve %q: %w", name, err)
		}
		raw, ok := args[name]
		if !ok {
			return nil, nil
		}
		var p string
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("resolve %q: %w", name, err)
		}
		if p == "" {
			return nil, nil
		}
		abs, err := pathspec.Resolve(env, p)
		if err != nil {
			return nil, err
		}
		return admission.Path(abs), nil
	}
}
