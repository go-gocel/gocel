// Package ext is the native extension authoring surface. Extensions are the
// framework's single capability unit: a named object that may expose callable
// positions (tools the model can invoke), hook positions (hook registrations
// the kernel fires), or both.
//
// Layer: L4 (extension). Module: authoring surface — the face of the extension
// subtree read by people who write extensions.
//
// Open surface: Extension (and its aliases Info, Position, Kind), Func together
// with New, MustNew, FromFunc, MustFromFunc and the Option constructors, Set
// with NewSet, ResolvePath, and the registry helpers re-exported from contract.
//
// This package holds no implementation of its own. It re-exports the three
// modules an author needs, so writing an extension takes one import:
//
//   - ext/callable — define one tool (Func, Option, constructors)
//   - ext/set      — install and hot-swap a collection (Set)
//   - ext/funcspec — signature to JSON Schema inference (used by callable)
//
// Each of those is atomic: one package, one kind of state. callable owns a
// single tool's state, set owns the collection's, funcspec owns none.
//
// May depend on: contract, protocol, ext/callable, ext/funcspec, ext/set.
//
// Must not: import ext/abi, ext/host, ext/lifecycle, ext/native or ext/evolve
// (those are separate modules with their own readers); import internal/*.
//
// The ext subtree splits by reader, not by directory depth:
//
//   - ext            — authoring surface (one import for an extension author)
//   - ext/callable   — one tool: Func, Option, New/FromFunc
//   - ext/funcspec   — pure inference: reflect.Type to JSON Schema
//   - ext/set        — install lifecycle of a collection
//   - ext/abi        — ABI protocol between an external host and the kernel
//   - ext/host       — host mechanism (compile a host blob into an Artifact)
//   - ext/lifecycle  — orchestration from Artifact to contract.Extension
//   - ext/native/*   — one concrete native extension per package: a tool the
//     model calls, or an interceptor the kernel fires
//   - ext/evolve     — meta-capability that changes the capability set
//
// Native extensions are Go-authored and built with this package; external
// extensions are host-compiled (wasm/lua/mcp/jsonrpc/skill) and installed via
// the evolve tools. The only difference is who produces them — both arrive at
// the session as the same Extension.
//
// 包 ext 是原生扩展作者面。扩展是框架唯一的能力单元：一个具名对象，可暴露可
// 调用位置（模型可调用的工具）、钩子位置（内核触发的钩子注册），或两者兼有。
//
// 层：L4（扩展）。模块：作者面——扩展子树中供扩展作者阅读的那一面。
//
// 开放能力：Extension（及别名 Info、Position、Kind）、Func 与 New、MustNew、
// FromFunc、MustFromFunc 及 Option 构造器、Set 与 NewSet、ResolvePath，外加
// 从 contract 再导出的注册表辅助函数。
//
// 本包不含自身实现，只再导出作者所需的三个模块，使写扩展只需一个 import：
//
//   - ext/callable —— 定义单个工具（Func、Option、构造函数）
//   - ext/set      —— 安装与热替换一个集合（Set）
//   - ext/funcspec —— 签名到 JSON Schema 的推导（callable 使用）
//
// 三者都是原子的：一个包只持有一类状态。callable 持有单个工具的状态，set 持有
// 集合的状态，funcspec 不持有状态。
//
// 允许依赖：contract、protocol、ext/callable、ext/funcspec、ext/set。
//
// 禁止：import ext/abi、ext/host、ext/lifecycle、ext/native 或 ext/evolve
// （它们是各有读者的独立模块）；import internal/*。
//
// ext 子树按读者切分，而非按目录深度：
//
//   - ext            —— 作者面（扩展作者一次 import）
//   - ext/callable   —— 单个工具：Func、Option、New/FromFunc
//   - ext/funcspec   —— 纯推导：reflect.Type 到 JSON Schema
//   - ext/set        —— 集合的安装生命周期
//   - ext/abi        —— 外部宿主与内核之间的 ABI 协议
//   - ext/host       —— 宿主机制（把宿主代码块编译为 Artifact）
//   - ext/lifecycle  —— 从 Artifact 到 contract.Extension 的编排
//   - ext/native/*   —— 每包一个具体的原生扩展：模型调用的工具，或内核触发的
//     拦截器
//   - ext/evolve     —— 改变能力集的元能力
//
// 原生扩展由 Go 编写，用本包构建；外部扩展由宿主编译（wasm/lua/mcp/
// jsonrpc/skill），经 evolve 工具安装。二者唯一区别是产出者——最终都以同一个
// Extension 进入会话。
package ext

import (
	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/ext/callable"
	"github.com/go-gocel/gocel/ext/set"
)

// Extension is the framework's capability unit.
// Extension 是框架的能力单元。
type Extension = contract.Extension

// Info is the authoritative description of an installed extension.
// Info 是已装扩展的权威描述。
type Info = contract.ExtensionInfo

// Position names an orthogonal capability position an extension occupies.
// Position 表示扩展占用的正交能力位置。
type Position = contract.Position

// Kind classifies how an extension was produced.
// Kind 表示扩展的产出方式。
type Kind = contract.ExtensionKind

const (
	// PositionCallable marks an extension that exposes model-callable tools.
	// PositionCallable 标记暴露模型可调用工具的扩展。
	PositionCallable = contract.PositionCallable
	// PositionInterceptor marks an extension that registers kernel hooks.
	// PositionInterceptor 标记注册内核钩子的扩展。
	PositionInterceptor = contract.PositionInterceptor

	// KindNative marks a Go-authored extension.
	// KindNative 标记 Go 编写的扩展。
	KindNative = contract.ExtensionKindNative
	// KindExternal marks a host-compiled extension.
	// KindExternal 标记宿主编译的扩展。
	KindExternal = contract.ExtensionKindExternal
)

// ── One tool (ext/callable) ─────────────────────────────────────────────

// Func is a tool built from a plain Go function.
// Func 是由普通 Go 函数构建的工具。
type Func = callable.Func

// Option configures a Func.
// Option 配置 Func。
type Option = callable.Option

// New defines a callable with an explicit name.
var New = callable.New

// MustNew is New but panics on failure.
var MustNew = callable.MustNew

// FromFunc builds a Func from any Go function.
var FromFunc = callable.FromFunc

// MustFromFunc is FromFunc but panics on failure.
var MustFromFunc = callable.MustFromFunc

// WithName sets the tool's name.
var WithName = callable.WithName

// WithDescription sets the tool's description.
var WithDescription = callable.WithDescription

// WithArgNames sets custom argument names.
var WithArgNames = callable.WithArgNames

// WithArgDescs sets custom argument descriptions.
var WithArgDescs = callable.WithArgDescs

// WithKind sets the tool kind classification.
var WithKind = callable.WithKind

// WithSource sets the tool source identifier.
var WithSource = callable.WithSource

// WithEffects declares the tool's side-effect classes.
var WithEffects = callable.WithEffects

// WithTimeout declares the tool's execution budget in milliseconds.
var WithTimeout = callable.WithTimeout

// ── A collection (ext/set) ──────────────────────────────────────────────

// Set is the live collection of installed extensions.
// Set 是已装扩展的活集合。
type Set = set.Set

// NewSet builds a Set over a callable registry and a hook registrar.
var NewSet = set.NewSet

// ── Callable contracts (defined once in contract) ───────────────────────

// Callable contracts are defined once in contract; this package re-exports
// them as aliases so the authoring surface stays importable on its own.
//
// 可调用契约只在 contract 定义一次；本包以别名再导出，使作者面可单独 import。
type (
	Callable       = contract.Callable
	ResultCallable = contract.ResultCallable
	Registry       = contract.Registry
	RegistryReader = contract.RegistryReader
)

// EffectiveEffects is contract.EffectiveEffects, re-exported.
var EffectiveEffects = contract.EffectiveEffects

// FromInfo is contract.FromInfo, re-exported.
var FromInfo = contract.FromInfo

// FromCallables is contract.FromCallables, re-exported.
var FromCallables = contract.FromCallables

// NormalizeToolCall is contract.NormalizeToolCall, re-exported.
var NormalizeToolCall = contract.NormalizeToolCall
