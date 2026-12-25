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

    "github.com/go-gocel/gocel/admission"
    "github.com/go-gocel/gocel/agent"
    "github.com/go-gocel/gocel/workspace"
)

// Pick a dialect by naming it. The factory returns model.ChatModel — the one
// contract the kernel knows — so a provider's concrete type never reaches you.
// 选方言靠命名。工厂返回 model.ChatModel——内核唯一认识的契约——提供方的具体类型
// 永远到不了你手里。
m, err := agent.OpenAI(agent.OpenAIConfig{BaseURL: "https://api.openai.com/v1", Model: "gpt-4o", APIKey: key})

ws, err := workspace.Open("/path/to/project")

// Every With* takes a public interface. Use the bundled implementation or
// pass your own — a model, a policy, a workspace, an extension are all
// replaceable as a whole.
// 每个 With* 都收一个公开接口。用内置实现，或传你自己的——模型、策略、沙箱、
// 扩展都可整体替换。
a, err := agent.New(
    agent.WithModel(m),                         // the only required option / 唯一必填项
    agent.WithWorkspace(ws),
    agent.WithExtension(agent.FileSystem()),    // what runs is what you named / 装什么由你决定
    agent.WithPolicy(admission.ReadOnly{}),     // or any admission.Policy / 或任何 admission.Policy
)
if err != nil { return err }
defer a.Close()

res, err := a.RunTurn(ctx, a.NewConversation(), a.TurnInput("hello"))
fmt.Println(res.Content, res.Reason)
```

A consumer imports `agent` plus the contract packages it names types from.
Nothing under `internal/` is reachable, and a test enforces that no public
signature names an internal type — the compiler and `go test` hold the
boundary, not a document.

消费者 import `agent`，以及它用到类型的契约包。`internal/` 下的一切都够不到，
并且有一个测试保证公开签名中不出现 internal 类型——守住边界的是编译器和
`go test`，不是文档。

## Replace any part

Each `With*` takes an interface defined where its consumers can reach it. To
replace a part, implement that interface and pass it; the bundled
implementations are only defaults.

每个 `With*` 收一个定义在其消费者可达之处的接口。要替换某一部分，实现该接口并传
入；内置实现只是默认值。

| Replace | Implement | Bundled default |
|---|---|---|
| the model | `model.ChatModel` | `agent.OpenAI` / `Anthropic` / `Gemini` |
| tools & hooks | `extension.Extension` (via `extension.NewExtension` or your own type) | `agent.FileSystem()` / `agent.Shell()` |
| the policy | `admission.Policy` | `admission.ReadOnly{}` / `AllowAll{}` / `DenyAll{}` / `Rules` |
| the sandbox | `workspace.Workspace` | `workspace.Open(root)` |
| human-in-the-loop | `hitl.InputResolver` | `hitl.InProcessInputResolver()` (installed by default) |
| the conversation | `conversation.Conversation` | `window.NewWindow(window.Settings{...})` via `agent.WithConversation`; zero Settings take the budget from the model's `ContextWindow` and the summarizer from the model itself |
| diagnostic logging | `*slog.Logger` | no output by default — the core writes nothing to files or stdout; pass a stdlib `*slog.Logger` and minimum level with `agent.WithLogger(logger, level)` |

`agent.WithLogger` configures diagnostic logging for the core runtime and its
bundled implementations (providers/transport, window, bundled tools, extension
hosts). Custom `model.ChatModel` / `conversation.Conversation` implementations
and host-owned persistence own their loggers: pass the same `*slog.Logger`
instance to both if one sink is desired. Core still emits boundary records
around custom implementations (model calls, tool calls, conversation
compact/context/append).

`agent.WithLogger` 只配置核心运行时及其内置实现的诊断日志（provider/transport、
window、内置工具、扩展宿主）。自定义 `ChatModel` / `Conversation` 与宿主持久化
各自持有 logger——若想落到同一 sink，把同一个 `*slog.Logger` 实例同时传过去即可；
核心仍会记录这些实现边界的模型调用、工具调用与 conversation compact/context/append。

## What the framework gives you by default

- **Window conversation** — `a.NewConversation()` returns the default
  conversation: round/token budgeting, elision, model-backed summary
  checkpoints. Manual compaction is a contract method: `conv.Compact(ctx)`.
- **Runtime tool mutation** — `a.Registry().Apply(ctx, upsert, remove)` replaces
  membership atomically; the next model call sees the new set.
- **Event stream** — `a.Events(ctx)` yields frames; a pending human request is
  an interrupt frame, the reply rides `a.Channel()` back.
- **Effect admission** — `agent.WithPolicy` judges every tool call
  (Allow / Ask / Deny); `Ask` parks the run on the `hitl.InputResolver`.
- **Changes at run time** — `a.Apply(opts...)` installs further extensions or
  changes the policy, prompt, step budget or resolver; the next turn sees
  them. Model, name and workspace are construction facts and are refused.
- **Retryable model failures** — retryable `*model.ModelError`s (including
  HTTP 200 SSE error frames, 408/429/5xx) get 3 retries with backoff; each
  retry emits a `MarkNotice` frame (`NoticeModelRetry`) on the event stream.
  `Meta.discard_partial_output` tells consumers to discard/replace partial
  output from the failed attempt before rendering the next attempt.

默认给你：window 会话策略（预算裁剪 + 模型摘要压缩，手动压缩是契约方法）、
运行时原子增删工具、事件帧流（人工介入走同一通道）、逐调用副作用准入、
运行中追加变更（下一轮生效）、可重试模型失败自动重试 3 次并发送
`NoticeModelRetry` 事件帧（`Meta.discard_partial_output` 提示丢弃失败尝试的部分输出）。

## Layout

Three layers, each depending only downward. Nothing imports upward and
nothing under `internal/` is importable from outside the module.

三层，各自只向下依赖。没有向上的 import，`internal/` 下的东西模块外够不到。

```
vocabulary      zero dependence — every other package speaks these
  model/          messages, tokens, generation options, ChatModel
  channel/        the transport envelopes (Channel, Event, Inbound)
  admission/      Effect, Resource, Scope, Request, Decision, Policy
  workspace/      Workspace, Containment

contracts       depend on vocabulary only
  event/          Frame, Inbound, PendingInput, DecisionInfo
  conversation/   the Conversation port
  result/         Result, TerminateReason
  extension/      Callable, Run, Sampler, Interceptor, ToolMeta, Extension,
                  Home, Registrar, CallableSink — tools and hooks are the
                  two positions one extension occupies
  hitl/           InputResolver, Run, the in-process resolver
  window/         the default Conversation: budget from the model, model-backed
                  summary, elision; Settings pins what the caller wants

assembly
  agent/          New / Apply / With* / RunTurn; factories for the bundled
                  models and tools

implementation   internal/ — the kernel (loop/), providers (model/…), tool
                  execution (toolkit/), extension hosts, session, …
```

| Vocabulary 词汇 | 契约 Contracts | 组装 Assembly | 实现 Implementation |
|---|---|---|---|
| `model` `channel` `admission` `workspace` | `event` `conversation` `result` `extension` `hitl` `window` | `agent` | `internal/*` |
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

## v0.8.0 migration notes (from v0.7.0)

v0.7.0 made `agent` the only public package, but `agent`'s own signatures
still named types from eighteen `internal/` packages — a consumer could not
call `WithModel` or `WithExtension` without importing something the compiler
refuses. v0.8.0 fixes that at the root: every type a consumer must name
lives in a public package, and a test keeps it that way.

v0.7.0 让 `agent` 成为唯一公开包，但 `agent` 自己的签名里仍点名了十八个
`internal/` 包的类型——消费者调用 `WithModel` 或 `WithExtension` 就必须 import
编译器拒绝的东西。v0.8.0 从根上修复：消费者必须点名的每个类型都在公开包里，
并由一个测试保持如此。

**One assembly path.** `agent.New(With...)` with every `With*` taking a public
interface; bundled implementations are reached through factories in `agent`
and go through the same `With*`. There is no second way to install anything.

**唯一组装路径。** `agent.New(With...)`，每个 `With*` 收一个公开接口；内置实现经
`agent` 里的工厂取用，走同样的 `With*`。安装任何东西都没有第二条路。

| v0.7.0 | v0.8.0 |
|---|---|
| `internal/model` | `model` (vocabulary and `ChatModel`); the dialects stay in `internal/model/*`, reachable via `agent.OpenAI` / `Anthropic` / `Gemini` |
| `internal/channel` | `channel` |
| `internal/event` | `event`; `admission.DecisionInfo` moved here as `event.DecisionInfo` |
| `internal/admission` | `admission` |
| `internal/workspace` | `workspace` |
| `internal/tools` (split) | `extension` holds the vocabulary (`Callable`, `Run`, `Interceptor`, `Extension`, `Home`, `Registrar`, …); dispatch and the implementations live in `internal/toolkit` |
| `internal/loop/conversation` | `conversation` |
| `internal/loop/runctx` (`InputResolver`, `Run`) | `hitl`; `runctx.InProcessResolver` → `hitl.InProcessInputResolver` |
| `internal/extension/contract` (`Extension`, `Home`, `Registrar`) | `extension` |
| `internal/session` (`Result`, `TerminateReason`) | `result` |
| `internal/window` | `window`; `Settings.Model` added so the budget and summarizer derive from the model inside `window.NewWindow`, and `agent.WithConversation` installs a policy |
| `react.AgentInput` | `agent.Input` |
| `agent.Agent.Seq()` | removed — `a.Channel().Seq()` |
| `agent.Agent.Registrar()` | removed — register interceptors through `Extension.Attach` |
| `extension.InstalledSet` (`Install` / `Uninstall` / `List`) | removed — no production caller; `Home.Set` → `Home.Sink` (`CallableSink`) |
| internal tools via `tools/native/*` | `agent.FileSystem()`, `agent.Shell(opts...)` |
| `tools` and `extension` | merged: one package `extension` carries both — tools and hooks are the two positions one extension occupies |

The kernel no longer installs a default human-in-the-loop strategy: a run
context without an `InputResolver` fails closed with `hitl.ErrInputUnavailable`.
`agent.New` supplies the in-process resolver, so agents assembled through
`agent` behave as before.

内核不再安装默认的人工介入策略：没有 `InputResolver` 的运行上下文以
`hitl.ErrInputUnavailable` fail-closed。`agent.New` 会提供进程内解析器，故经
`agent` 组装的 agent 行为不变。

The boundary is now enforced by tests, not by convention:
`TestPublicSignaturesNameNoInternalType` type-checks every public package and
refuses an internal type anywhere in an exported symbol's type;
`TestInternalNeverNamesAssemblySymbols` refuses any `internal/` file that
names `agent.New`, `*agent.Agent`, `Option` or a `With*`.

边界现在由测试而非约定保证：`TestPublicSignaturesNameNoInternalType` 对每个公开包
做类型检查，拒绝导出符号类型中任何位置的 internal 类型；
`TestInternalNeverNamesAssemblySymbols` 拒绝 `internal/` 下任何文件点名
`agent.New`、`*agent.Agent`、`Option` 或任一 `With*`。

## v0.9.0 release notes (from v0.8.0)

One breaking removal and one fix.

**Removed: per-call environment block.** `agent.WithEnvironment` and
`RunContext.Environment` are gone. The engine no longer injects
`permission` / `workspace_root` / `tokens_used` / `step` / `max_steps` into
model calls. Put fixed context in `WithSystemPrompt`; inject per-call context
through hook/interceptor rewriting of `Call.Messages`.

**Fixed: read default skeleton threshold.** The default skeleton boundary now
equals the 2000-line display cap instead of 500 lines: files up to 2000 lines
return their content (still capped at 50KB with a continuation offset); only
files above 2000 lines default to a skeleton.

一处破坏性移除与一处修复。

**移除逐调用环境块。** `agent.WithEnvironment` 与 `RunContext.Environment`
已删除；引擎不再向模型调用注入 `permission` / `workspace_root` /
`tokens_used` / `step` / `max_steps`。固定信息写入 `WithSystemPrompt`，逐调用
信息经 hook/interceptor 改写 `Call.Messages` 注入。

**修复 read 默认骨架阈值。** 默认 skeleton 边界与 2000 行展示上限对齐，不再是
500 行：2000 行及以内的文件返回内容（仍按 50KB 截断并给续读 offset），只有超过
2000 行才默认返回 skeleton。

## v0.10.0 release notes (from v0.9.0)

New diagnostic logging, OpenAI SSE error surfacing, and model-call retries.

**Diagnostic logging.** `agent.WithLogger(l *slog.Logger, level slog.Level)` is
the single public logging entry. Without it the core emits nothing; the sink
and format stay user-owned, `Apply` swaps logger and level for the next turn,
and bundled providers/transport, tools, extension hosts, conversation
boundaries and session run identity are covered. Custom `ChatModel` /
`Conversation` implementations and host-owned persistence own their loggers.

**OpenAI error frames.** In-stream SSE `error` frames on HTTP 200 responses
(and HTTP 200 error envelopes) now surface as `*model.ModelError`, preserving
the provider message and accepting object/string error shapes and numeric/string
status/code values. Transient failures such as 408/429/5xx are marked
retryable instead of surfacing as `empty model response`.

**Retry notices.** Retryable model failures get up to 3 retries with backoff
(1 initial attempt + 3 retries). The React loop owns the retry budget and
suppresses transport-internal retries for that call so attempts do not
multiply across layers. Each retry publishes a `NoticeModelRetry` `MarkNotice`
frame on the channel carrying `attempt`, `max_retries`, and
`discard_partial_output` so consumers can replace partial output from the
failed attempt.

新增诊断日志、OpenAI SSE 错误帧上浮与模型调用重试。

**诊断日志。** `agent.WithLogger(l *slog.Logger, level slog.Level)` 是唯一公开
日志入口；未配置时核心零输出，落点/格式由使用者决定，`Apply` 可替换 logger 与
级别并在下一轮生效，覆盖内置 provider/transport、工具、扩展宿主、conversation
边界与 session 运行身份。自定义 `ChatModel` / `Conversation` 与宿主持久化自行
持有 logger。

**OpenAI 错误帧。** HTTP 200 流内的 SSE `error` 帧（及 HTTP 200 error 响应体）
现在返回 `*model.ModelError`，保留提供方消息，兼容对象/字符串错误形态与数字/
字符串 status/code；408/429/5xx 等瞬时故障标记可重试，不再误报
`empty model response`。

**重试通知。** 可重试模型失败最多重试 3 次并带退避（首次调用 + 3 次重试）。React
循环拥有重试预算，并对该次调用抑制 transport 内部重试以避免跨层相乘；每次重试
在 channel 上发布 `NoticeModelRetry` 通知帧，携带 `attempt`、`max_retries` 与
`discard_partial_output`，供消费方替换失败尝试的部分输出。

## Examples

可运行的最小路径，全部用真实模型验证过（模型经环境变量配置）。

| 示例 | 演示什么 |
|---|---|
| `examples/agent_fs` | 最小完整 agent：真实模型 + 内置文件工具 + 沙箱 + 只读策略，零自定义实现 |
| `examples/custom_policy` | 替换两个部分：自定义 `admission.Policy`（读放行/写拒绝/执行 Ask）+ 自定义 `hitl.InputResolver`（stdin 审批） |
| `examples/hook` | 用 Go 写一个只占钩子位置的扩展：`Interceptor` 观察每次工具调用 |
| `examples/hosts` | 三种非 Go 宿主各编译成一个扩展：Lua（工具+钩子）、JSON-RPC（子进程服务）、Skills（目录） |
| `examples/mcp` | 真实的 MCP 服务器（`examples/mcp/server.py`，独立进程）经 `agent.MCP` 装入，模型调用其工具 |
| `examples/wasm` | 手工按 guest ABI 汇编的 67 字节 WebAssembly 模块经 `agent.WASM` 装入 |
| `examples/session` | 一个 agent 的完整生命周期：多轮记忆、事件流、上下文压缩、`Apply` 运行时装工具 |
| `examples/compact` | 手动压缩：`Compact`（应用策略，预算内不裁）与 `CompactNow`（立即压缩并摘要），以及自定义 `conversation.Conversation` 时自己实现 `Compact` |
| `examples/logging` | `agent.WithLogger(logger, level)`：使用者自定义 sink，目的地选 stderr 或文件，核心默认零输出 |

```bash
go run ./examples/agent_fs
go run ./examples/custom_policy   # 会停下来等 stdin 输入 approve / reject
go run ./examples/hook
go run ./examples/hosts
go run ./examples/mcp             # 需要 python3
go run ./examples/wasm
go run ./examples/session
go run ./examples/compact
go run ./examples/logging    # 默认写 stderr；GOCEL_LOG_FILE=... 写文件
```

环境变量（从 pi 的模型配置取）：

```bash
export GOCEL_BASE_URL=http://10.0.0.3:21081/v1
export GOCEL_MODEL=scnettokenplan/DeepSeek-V4.1-Flash
export GOCEL_API_KEY=<token>
```

非 Go 宿主的工厂都在 `agent` 里：`agent.MCP`、`agent.Skills`、`agent.JSONRPC`、`agent.WASM`、`agent.Lua`，每个返回 `extension.Extension`，走同一个 `WithExtension`。

## Development

- Tests: `go test ./...`. The public surface and the internal boundary are
  enforced by tests in `agent/` (`surface_test.go`, `internal_boundary_test.go`)
  in addition to the compiler's `internal/` rule.
- Architecture rules live in [AGENTS.md](AGENTS.md). One refinement: a package
  under `internal/` may import `agent` for a contract type but never names
  `New`, `*Agent`, `Option` or a `With*` — the test above holds that line.
- License: Apache-2.0
