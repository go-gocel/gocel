// Package mcp adapts a Model Context Protocol server to the host-agnostic
// extension contract (ext/abi). It is a config-driven host: the "code blob"
// is a JSON launch description, and the server's advertised catalog is
// expanded into many first-class tools — one per remote tool — so the model
// calls a remote tool directly instead of walking a list/call dispatch tool.
//
//	{"name": "files", "command": "npx", "args": ["-y", "@mcp/server-filesystem", "/data"],
//	 "env": {"KEY": "v"}, "effects": ["exec", "network"]}
//
// Each produced tool carries the remote name, description and input schema.
// Invoking it performs one MCP tools/call; a server emitting
// notifications/progress during the call is forwarded as an advisory
// tool-output frame — the adapter is Go, so the run context still carries the
// runtime's emitter. The same path surfaces the server's
// notifications/message logging as tool-output frames while a call is in
// flight, so server-side diagnostics reach the run's event stream. A server
// ping is answered with an empty result (the client's one mandatory reply).
// A launch spec opts into the client-side capabilities one flag at a time:
// "roots": true lets the server ask roots/list and learn the session's
// workspace root and working directory; "sampling": true lets the server ask
// the run's model for a completion; "elicitation": true lets the server ask
// the human for structured data over the run's channel. All are off by
// default, and a request for one that was not granted is refused
// method-not-found — the operator grants capabilities explicitly, they are
// never inferred.
//
// A launch spec may also opt into the interceptor position with "events": true.
// The server then receives every agent lifecycle event as a namespaced
// notification (notifications/gocel/event), becoming an observer that can
// audit or record the run. A notification cannot answer, so an MCP hook handler
// observes and fails closed on a dead connection — it never rewrites kernel
// state (there is no reply channel to carry a rewrite).
//
// A live server may advertise more tools later with
// notifications/tools/list_changed. The compiled artifact carries a Reload
// subscription the lifecycle manager runs after install: on each notification
// the host re-reads the catalog and the extension's tool set hot-swaps in
// place — no restart, no remove-then-add race. The server is a resource the
// connection owns, so it outlives the run that installed it.
//
// The launch description is validated at compile time (the process is started
// and the initialize handshake completes) before any tool becomes visible, so
// the lifecycle manager never probes a remote tool by invoking it.
//
// 包 mcp 把 Model Context Protocol 服务适配到宿主无关扩展契约（ext/abi）。
// 它是配置驱动宿主：「代码块」是 JSON 启动描述，服务声明的目录被展开为多个
// 一级工具——每个远程工具一个——使模型直接调用远程工具，而非走
// list/call 分发工具。
//
//	{"name": "files", "command": "npx", "args": ["-y", "@mcp/server-filesystem", "/data"],
//	 "env": {"KEY": "v"}, "effects": ["exec", "network"]}
//
// 每个产出的工具携带远程名、描述与入参 schema。调用它执行一次 MCP
// tools/call；调用期间服务端发出的 notifications/progress 被转发为建议性工具
// 输出帧——适配器是 Go，故运行上下文仍携带 runtime 的 emitter。同一路径在调用
// 进行中把服务端的 notifications/message 日志呈现为工具输出帧，使服务端侧诊断
// 抵达运行的事件流。服务端 ping 以空结果应答（客户端唯一必须的应答）。启动描述
// 逐项选择客户端能力："roots": true 让服务端请求 roots/list，获知会话的工作区
// 根与工作目录；"sampling": true 让服务端请本次运行的模型补全；
// "elicitation": true 让服务端经运行的通道请人类给结构化数据。全部默认关闭；
// 对未授予能力的请求以 method-not-found 拒绝——运维方显式授予能力，绝不被推断。
//
// 启动描述还可用 "events": true 选择模块位置。此时服务端把每个 agent 生命周期
// 事件作为带命名空间的通知（notifications/gocel/event）收到，成为可审计/记录的
// 观察者。通知无法应答，故 MCP 模块只观测，并在连接断开时 fail-closed——它
// 绝不改写内核状态（没有承载改写的应答通道）。
//
// 活动服务可稍后经 notifications/tools/list_changed 声明更多工具。编译产物携带
// 一个 Reload 订阅，lifecycle 管理器在安装后运行它：每次通知时宿主重读目录，
// 扩展的工具集就地热替换——不重启，无 remove-then-add 竞态。服务进程是连接
// 拥有的资源，故比安装它的那次运行活得更久。
//
// 启动描述在编译期即验证（进程启动并完成 initialize 握手）后才使任何工具可见，
// 故 lifecycle 管理器绝不通过调用远程工具来做探测。
//
// JSON-RPC 2.0 client for the MCP stdio transport: newline-delimited
// messages, request/response correlation by id, and server-initiated traffic
// routed by kind — notifications/progress to the waiting caller,
// notifications/message to the logging sink,
// notifications/tools/list_changed to the catalog watcher, ping and
// (when opted in) roots/list answered, any other request refused
// method-not-found so the server never hangs. No third-party dependency.
//
// MCP stdio 传输的 JSON-RPC 2.0 客户端：换行分隔消息、按 id 关联请求与
// 响应、按类别路由服务端主动流量——notifications/progress 投给等待中的调用方，
// notifications/message 投给日志汇聚点，notifications/tools/list_changed 投给
// 目录观察者，ping 与（选择后）roots/list 被应答，其余请求以 method-not-found
// 拒绝，使服务端永不挂起。零第三方依赖。
//
// Per-server MCP connection: lazily started stdio process, the initialize
// handshake, cached tools/list, and tools/call.
//
// 单服务 MCP 连接：惰性启动的 stdio 进程、initialize 握手、
// tools/list 缓存与 tools/call。
//
// Server-initiated requests that call BACK into gocel: sampling/createMessage
// (the server asks the model for a completion) and elicitation/create (the
// server asks the human for data). Both are opt-in per launch spec, both run
// off the read loop (a model call and a human wait are slow, and blocking the
// read loop would stall every other server message), and both emit an audit
// frame so the run's event stream records that an extension drove the model or
// the human.
//
// Fail-closed everywhere: without the opt-in the request is refused
// method-not-found by the transport; with the opt-in but no run context, no
// model runtime, or no human channel, the server gets a JSON-RPC error rather
// than a fabricated result.
//
// 服务端主动请求中反向调用 gocel 的部分：sampling/createMessage（服务端请模型
// 补全）与 elicitation/create（服务端请人类给数据）。二者均按启动描述 opt-in，
// 且都在读循环之外运行（模型调用与等人都是慢操作，阻塞读循环会卡住其余所有
// 服务端消息）；二者都发一条审计帧，使运行事件流记录到「扩展驱动了模型/人类」。
//
// 处处 fail-closed：未 opt-in 时传输层以 method-not-found 拒绝；已 opt-in 但无
// 运行上下文、无模型 runtime 或无人类通道时，服务端得到 JSON-RPC 错误，而非
// 编造的结果。
package mcp
