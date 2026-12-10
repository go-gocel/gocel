// Package input owns what happens when a run stops to wait for a human: the
// pending request, the strategy that obtains the answer, and the escalation
// chain that composes strategies.
//
// # 它是什么
//
// 人工介入模块：运行停下来等人时发生的全部事情——待决请求、取得答案的策略、
// 以及把策略串成升级链的组合子。
//
// # 在项目中的位置
//
// 叶子模块：只依赖标准库。internal/loop 在自己的输入路径上调用它；宿主实现
// 其中的 Resolver 以接入自己的审批通道（UI、工单、CLI……）。
//
// # 开放的 API
//
//	Resolver / ResolverFunc   ← 宿主实现的策略
//	Escalate                  ← 把若干策略组合成升级链
//	PendingInput              ← 一次待决请求（谁在等、等什么、等多久）
//	PendingInputStateKey      ← 待决请求在共享状态中的键
//	ErrUnavailable / ErrSuspended ← 无法取得输入 / 运行被停驻
//
// # 怎么用
//
// 需要一个审批通道时实现 Resolver 并在装配时注入；不实现则运行使用进程内策略
// （发布请求帧并阻塞等待）。返回值永远 fail-closed：取不到答案就不放行。
package input