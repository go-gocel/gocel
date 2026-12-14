// Package loop is the tree for one capability area: driving one run. The area
// is organized by role, each role a subpackage; the root owns no symbols of
// its own and exists only to name the tree. It is a top-level capability area,
// the peer of model, tools and extension.
//
// # 它是什么
//
// 运行内核是一个能力面，不是一个包。子包按角色划分，根目录不声明任何符号，
// 只为这棵树命名：
//
//	react/        ReAct 循环；声明它消费的 Ports（消费侧契约）
//	exec/         模型调用与工具派发；实现 react.Ports
//	runctx/       per-run 环境：契约、实现、进程内等人策略
//	hooks/        拦截器集合（Registrar + FrameSource 实现）
//	registry/     可调用集
//	state/        共享键值状态
//	conversation/ Conversation 契约（默认实现是 window.Window）
//
// # 在项目中的位置
//
// 主干。向下依赖 model、event、channel、tools、admission、session、workspace。
// 向上只被 agent 使用。装配发生在 agent（组装根）：它直连各子包的构造器，把
// 会话机制与 per-run 对象拼装后交给 react.Kernel。扩展永远只见
// runctx.RunContext 与 extension/contract 的把手，不得接触本树其它类型。
package loop
