// Package stepindex carries the loop step cursor as a context value.
//
// It is a pure tracing value, not identity or configuration: it exists so that
// a hook fired during step N can be correlated with that step. Both the
// executor (which injects it) and the hooks collection (which reads it) depend
// on it, which is why it sits below both rather than inside either.
//
// Package stepindex 以 context 值承载循环步骤游标。
//
// 它是纯追踪值，不是身份或配置：其存在只为让第 N 步触发的钩子能关联到该步。
// executor（写入）与 hooks 集合（读取）都依赖它，故它位于二者之下而非其一之内。
package stepindex
