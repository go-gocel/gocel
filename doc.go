// Package gocel assembles an agent out of the functional modules and is the
// only place in the project that knows all of them.
//
// # 它是什么
//
// 装配根：把配置变成活的 agent。它是全项目唯一横跨所有模块的地方。
//
// # 在项目中的位置
//
// 顶层。它 import internal/loop、model、tools、extension、admission、input、
// workspace，并把它们接成一个可运行的 Agent。任何模块都不得 import 本包。
//
// # 开放的 API
//
//	New / Option / With*        ← 装配：模型、扩展、工作区、策略、环境、人工介入
//	Agent.RunTurn               ← 跑一轮
//	Agent.NewConversation       ← 新建一段会话历史
//	Agent.Registry / Registrar  ← 交给扩展的两个把手
//	Agent.Channel               ← 事件流与输入流
//	Agent.Extension / Callables ← 把 agent 自身暴露成一个工具
//	Agent.Close                 ← 释放全部扩展
//
// # 怎么用
//
//	a, err := gocel.New(gocel.WithModel(m), gocel.WithPolicy(p))
//	res, err := a.RunTurn(ctx, a.NewConversation(), input)
//
// 订阅事件用 a.Channel()；装扩展用 gocel.With(ext…)。装配之外不要构造任何内核
// 类型——它们不在公开面上。
package gocel