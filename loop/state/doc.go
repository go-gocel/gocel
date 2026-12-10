// Package state 是共享的键值状态：跨步骤、跨工具、跨 agent 的事实存放处，带变更监听。
//
// # 它是什么
//
// 一个并发安全的 map，支持按键前缀 Watch 变更。待决的人工介入请求也记录在这里。
//
// # 在项目中的位置
//
// loop 的叶子子包。只依赖标准库。被 runctx、exec 使用；经 RunContext.State() 暴露。
//
// # 开放的 API
//
//	StateManager / State / NewStateManager()   契约、实现、构造
//	Get / Set / Delete / Clear / Keys / Snapshot
//	Watch(keys, fn) func()                     监听一组键的变更，返回取消函数
//	StateChange / StateChangeFn                变更事件
//
// # 怎么用
//
// 工具经 runCtx.State() 读写；需要等待某个事实时用 Watch。
package state
