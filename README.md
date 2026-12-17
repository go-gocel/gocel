# gocel

An agent kernel in Go — a small ReAct loop, the contracts it drives, and the
mechanism packages beneath it. Tools and hooks are one concept: the
**extension**; the framework installs nothing on its own, what runs is exactly
what you import and name.

Go 编写的 agent 内核——一个小而完整的 ReAct 循环、它驱动的契约，以及其下的机制
包。工具与钩子是同一个概念：**扩展**。框架不替你做任何决定，运行什么，取决于
你 import 并命名了什么。

## Quick start

```go
import (
    "context"

    agent "github.com/go-gocel/gocel/agent"
    extcontract "github.com/go-gocel/gocel/internal/extension/contract"
    "github.com/go-gocel/gocel/internal/model/openai"
    "github.com/go-gocel/gocel/internal/tools/native/read"
)

// Pick your provider by import — the kernel knows only the ChatModel contract.
// 选方言靠 import——内核只认识 ChatModel 契约。
m, err := openai.New(openai.Config{BaseURL: "https://api.openai.com/v1", Model: "gpt-4o", APIKey: key})

// Fold the tools you imported into a named extension.
// 把你 import 的工具折成一个命名的扩展。
ext := extcontract.NewExtension("fs", read.Tools(), nil)

a, err := agent.New(
    agent.WithModel(m),            // the only required option / 唯一必填项
    agent.WithExtension(ext),      // what runs is what you named / 装什么由你决定
)
defer a.Close()

res, err := a.RunTurn(ctx, a.NewConversation(), a.TurnInput("hello"))
fmt.Println(res.Content)
```

## What the framework gives you by default

- **Window conversation** — the default conversation is a context-window
  policy: round/token budgeting, elision, model-backed summary checkpoints.
  Manual compaction is a contract method: `conv.Compact(ctx)`.
- **Runtime tool mutation** — `a.Registry().Apply(ctx, upsert, remove)` replaces
  membership atomically; the next model call sees the new set.
- **Event stream** — `a.Events(ctx)` yields frames; a pending human request is
  an interrupt frame, the reply rides the same channel back.
- **Effect admission** — `agent.WithPolicy` judges every tool call
  (Allow / Ask / Deny); `Ask` parks the run on your `InputResolver`.

默认给你：window 会话策略（预算裁剪 + 模型摘要压缩，手动压缩是契约方法）、
运行时原子增删工具、事件帧流（人工介入走同一通道）、逐调用副作用准入。

## Layout

Everything but `agent` lives under `internal/`; the tree below is rooted there.
除 `agent` 外都在 `internal/` 下，下图以 `internal/` 为根。

```
loop/        the kernel: react (the loop) · exec (model & tool dispatch) ·
             runctx (per-run environment & HITL strategy) · hooks ·
             registry · state · conversation (contract)
model/       message vocabulary · transport · openai / anthropic / gemini
tools/       runtime positions: Callable · Interceptor · Run/Sampler views
extension/   management: Extension bundles · set · hosts (mcp/wasm/lua/...) ·
             dsl
window/      context-window policy (the default conversation)
admission/   effect policies          channel/  event + input transport
session/     durable records          event/    frame & human-input vocabulary
```

## v0.5.0 migration notes (from v0.4.0)

| v0.4.0 | v0.5.0 |
|---|---|
| `bundle.DefaultTools()` | import `tools/native/*`, fold into `extcontract.NewExtension`, pass via `agent.WithExtension` |
| `bundle.NewModel(ModelSpec{...})` | import the dialect: `openai.New(openai.Config{...})` etc. |
| `agent.With(exts...)` | renamed `agent.WithExtension(exts...)` |
| `turn.Run(...)` | `agent.RunTurn` + `agent.Events`/`Seq` directly |
| `input.*` (PendingInput/Inbound) | `event.*`; the wait strategy is `runctx.InputResolver` |
| `window` opt-in | the default conversation (`agent.NewConversation()`) |
| `loop.Assemble` | the agent wires mechanisms directly |
| `transport.ScanSSE` | `transport.NewSSEScanner` |

The framework no longer installs a default toolset: an agent without
`WithExtension` is a valid, tool-less chat agent. Choice belongs to the caller.

框架不再自带默认工具集：不带 `WithExtension` 的 agent 是合法的无工具对话 agent。
选择权归调用方。

## v0.5.1 release notes (from v0.5.0)

One fix: the human-approval "modified" verdict is now lossless.

- `exec.Admit` returns `(edited string, modified bool, err)`. The empty string no
  longer doubles as the "unchanged" sentinel, so an explicit edit to empty
  arguments reaches the tool verbatim instead of being silently replaced by the
  originals.
- A "modified" reply without `modified_args` is malformed and refuses the call
  (fail-closed) instead of degrading to approve-with-original-arguments.
- A "modified" verdict no longer ends adjudication: the remaining declared
  effects are still judged, with requests rebuilt from the edited arguments.
  `exec.RequestOf` gains an arguments parameter and `exec.Admit` takes the
  call's own arguments.

Only callers of `exec.Admit`/`exec.RequestOf` are affected; the
approve/refuse/suspend paths are unchanged.

一处修复：人工审批的 "modified" 裁决不再丢信息。`exec.Admit` 返回
`(edited string, modified bool, err)`；畸形回复拒绝之；其余 effect 以修改后的
参数重建请求继续裁决。仅 `exec.Admit`/`exec.RequestOf` 的调用方受影响。

## v0.5.2 release notes (from v0.5.1)

One fix: `event.Frame.Seq` is actually assigned.

`channel.Publish` stamped the sequence only on the envelope
(`channel.Event.Seq`); the frame inside — the payload every consumer unwraps —
stayed zero, so consumers detecting lossy gaps via `Frame.Seq` (`agent.Events`,
extension frame observation) never saw a sequence.

The channel now also stamps any payload implementing the new
`channel.SequenceCarrier` interface (`SetSeq`) inside Publish, before the event
enters the ring or reaches a subscriber — a post-publish write would race the
fanout. `event.Frame` satisfies the interface structurally; no existing
signature changed. Four unused MCP symbols found by staticcheck were removed.

一处修复：`event.Frame.Seq` 真正被赋值。此前通道只在信封上盖序号，解包出的帧
序号恒为零；通道现在在扇出前给实现了新增 `channel.SequenceCarrier` 接口
（`SetSeq`）的载荷盖章，`event.Frame` 结构化满足该接口，无既有签名变更。另
清理 staticcheck 发现的 4 个未使用 MCP 符号。

## v0.6.0 migration notes (from v0.5.2)

Four breaking changes to the public surface, plus a round of glue removal
along the `With*` options. The framework installs nothing on its own; what
runs is still exactly what you import and name.

| v0.5.2 | v0.6.0 |
|---|---|
| `evolve.New(hosts, set)`, the `evolve` package | removed — write a request button over `Agent.Apply(WithExtension(...))` if you want one |
| `admission.EffectEvolve` | removed — its only consumer was `evolve` |
| `Extension.RegisterHooks(Registrar)` | `Extension.Attach(Home) (detach func())` — the home (`Registrar` + `InstalledSet`) is handed over once, at install |
| `extcontract.NewExtension(name, callables, registerHooks)` | `NewExtension(name, callables, attach func(Home) func())` |
| `runctx.NewRunContext(sessionID, invocation, runPath, ws, state, ch, environment, opts)` | `runctx.NewRunContext(runctx.Params{...}, opts)` — every field is named |
| `exec.WithHooks(r extcontract.Registrar)`, `exec.NewSampler(m, r Registrar)` | take `hooks.HookRegistry` — the `*hooks.Hooks` you already hold |

`Agent.Apply(opts ...Option)` is new: an `Option` is now one change to a
running agent. `New` applies the first batch; `Apply` applies more later.
Model, name and workspace are construction facts and are refused at run
time; everything else takes effect on the next turn.

`NewRunContext` by name is the one most callers meet. The seven positional
arguments were the seven fields of the run context laid out in order, three
strings then four interfaces, so a transposed `state` and `channel` compiled
silently. Named fields turn that into a compile error. The zero `Params` means
what seven `nil` arguments meant.

四处破坏性变更，外加一轮沿 `With*` 选项的粘合消除。框架仍不自行安装任何东西。

- `extension/evolve` 包与 `admission.EffectEvolve` 删除：它替所有宿主决定了「模型可
  自行安装」。需要请求按钮的宿主在 `Agent.Apply(WithExtension(...))` 之上自写。
- `Extension.RegisterHooks(Registrar)` → `Extension.Attach(Home) (detach func())`：
  家（`Registrar` + `InstalledSet`）在安装时一次性移交；`NewExtension` 第三个参数
  随之变为 `attach func(Home) func()`。
- `runctx.NewRunContext` 的 7 个位置参数 → `runctx.Params{...}`：字段全部具名，
  `state` 与 `channel` 错位由编译器拒绝；零值 `Params` 等价于原来的 7 个 `nil`。
- `exec.WithHooks` 与 `exec.NewSampler` 直接接收 `hooks.HookRegistry`：即你已持有的
  `*hooks.Hooks`，运行时类型断言变为编译期检查。

`Agent.Apply(opts ...Option)` 新增：Option 成为对运行中 agent 的一次变更。`New` 应用
首批，`Apply` 此后追加；model、name、workspace 是构造事实，运行时变更被拒绝，其余
下一轮生效。

## v0.7.0 migration notes (from v0.6.0)

One breaking change: the public surface is now exactly
`github.com/go-gocel/gocel/agent`. Every other package moved under
`internal/`. The migration is one substitution — insert `/internal` after
`github.com/go-gocel/gocel`:

| v0.6.0 | v0.7.0 |
|---|---|
| `github.com/go-gocel/gocel/agent` | unchanged |
| `.../admission`, `.../channel`, `.../event`, `.../session`, `.../window`, `.../workspace` | `.../internal/...` |
| `.../extension/...` | `.../internal/extension/...` |
| `.../loop/...` | `.../internal/loop/...` |
| `.../model/...` | `.../internal/model/...` |
| `.../tools/...` | `.../internal/tools/...` |

Go's internal rule then does the rest: a package under `internal/` is only
importable by code rooted at `github.com/go-gocel/gocel/`. A consumer outside
that tree cannot reach these packages at all, so a module that needs them
must be rooted at a sub-path of `github.com/go-gocel/gocel/` (its own
`go.mod`, with `module github.com/go-gocel/gocel/<name>`) — gocel-e2e is the
first such consumer.

The flat-layout boundary test is removed with the move: the module boundary
is now compiler-enforced, but the intra-module layering rules it encoded are
no longer pinned by a test.

一处破坏性变更：对外只剩 `github.com/go-gocel/gocel/agent`，其余包全部移入
`internal/`。迁移就是一次替换：在 `github.com/go-gocel/gocel` 后插入 `/internal`。
此后 Go 的 internal 规则接管：`internal/` 下的包只能被
`github.com/go-gocel/gocel/` 树内的代码导入。树外消费者必须把模块根落在
`github.com/go-gocel/gocel/<name>`（子路径模块），gocel-e2e 即首个这样的消费者。
扁平布局的边界测试随迁移移除：模块边界已由编译器保证，但它编码的模块内分层规则
不再有测试固定。

## Development

- Tests: `go test ./...` — the `internal/` boundary is enforced by the compiler.
- Architecture rules live in [AGENTS.md](AGENTS.md).
- License: Apache-2.0
