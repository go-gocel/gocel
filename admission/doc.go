// Package admission answers one question: may this call happen? It owns the
// vocabulary of permission — what a call wants to do (Effect), what it touches
// (Resource/Scope), who decides (Policy) and what was decided (DecisionInfo).
//
// # 它是什么
//
// 准入模块只回答一个问题：这一次调用允不允许。它拥有权限词汇：调用想做什么
// （Effect）、碰的是什么（Resource/Scope）、谁裁决（Policy）、以及裁决结果
// （DecisionInfo）。
//
// # 在项目中的位置
//
// 叶子模块：只依赖标准库。tools 用它声明副作用，internal/loop 用它强制策略，
// 根包用它把宿主的策略装进运行。
//
// # 开放的 API
//
//	Policy / PolicyFunc / Admit / Intersect / RequestOf  ← 裁决入口与组合
//	AllowAll / DenyAll / ReadOnly / Within / Rules      ← 内置策略
//	Request / Resource / Scope / Path / Hostname        ← 调用所触达的对象
//	Effect / ParseEffect / EffectSet / AllEffects       ← 副作用及其集合
//	DecisionInfo                                        ← 裁决在事件流上的载荷
//
// # 怎么用
//
// 宿主实现 Policy（或直接选一个内置策略），在装配时交给 agent；模块只声明自己
// 的 Effect，绝不自行判断是否放行。裁决的观测走事件流，不注册回调。
package admission