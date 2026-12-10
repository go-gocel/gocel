// Package loop is the tree for one capability area: driving one run. The area
// is organized by role, each role a subpackage; the root itself only assembles.
//
// # 它是什么
//
// 运行内核是一个能力面，不是一个包。子包按角色划分，根目录只做装配：
//
//	react/        ReAct 循环；声明它消费的 Ports（消费侧契约）
//	exec/         模型调用与工具派发；实现 react.Ports
//	runctx/       per-run 环境：契约、实现、进程内等人策略
//	hooks/        拦截器集合（Registrar + FrameSource 实现）
//	step/         步骤游标（context 值）；hooks 读、exec 写
//	registry/     可调用集
//	state/        共享键值状态
//	conversation/ 内存会话历史 + Conversation 契约
//	(spec.go)     Assemble 的输入规格；根不再声明其它符号
//
// # 在项目中的位置
//
// 主干。向下依赖 model、event、channel、tools、admission、input、session、
// workspace。向上只被 agent 使用；internal/ 使模块外无法命名任何具体类型。
//
// # 怎么用
//
// agent 调用 Assemble 的构造方法得到会话机制，每次运行构造一次 runctx.RunContext
// 与 react.Ports，再交给 react.Kernel。扩展永远只见 runctx.RunContext 与
// extension/contract 的把手，不得接触本树其它类型。
package loop
