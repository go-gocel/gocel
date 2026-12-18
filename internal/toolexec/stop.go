package toolexec

import (
	"errors"
)

// ErrStopRun is the sentinel every StopError carries, so an interceptor can be
// detected with errors.Is(err, ErrStopRun) as well as errors.As.
//
// ErrStopRun 是每个 StopError 携带的哨兵，使拦截器既可经 errors.Is(err,
// ErrStopRun) 也可经 errors.As 被识别。
var ErrStopRun = errors.New("toolexec: run stopped")

// StopError is a control signal an Interceptor returns to end the run
// orderly: the loop stops, the terminal reason becomes TerminateAborted, and
// Reason is carried to the caller. It is the sibling of ErrInputSuspended —
// both are signals the kernel must tell apart from a failure, one parking the
// run, the other halting it.
//
// It is not a failure, and it grants no authority: any interceptor that can
// block a call could already end the run by failing it. StopError only makes
// the intent honest — an intentional halt reads as a halt, not a crash — and
// keeps the trace produced so far.
//
// StopError 是 Interceptor 返回以有序结束运行的控制信号：循环停止，终态原因变为
// TerminateAborted，Reason 传给调用方。它与 ErrInputSuspended 是同类——都是内核
// 必须与失败区分开的信号，一个停驻运行，一个停止运行。
//
// 它不是失败，也不授予任何权限：任何能阻断调用的拦截器本就能以待错误结束运行。
// StopError 只是让意图诚实——有意停止表现为停止而非崩溃——并保留迄今产出的轨迹。
type StopError struct {
	// Reason is the human-readable cause carried to the run result. Empty
	// falls back to session.DefaultAbortReason when the loop writes the result.
	//
	// Reason 是传给运行结果的可读原因。为空时回落到 session.DefaultAbortReason。
	Reason string
}

// Error renders the stop signal.
//
// Error 渲染停止信号。
func (e *StopError) Error() string {
	if e.Reason == "" {
		return "toolexec: run stopped"
	}
	return "runtime: run stopped: " + e.Reason
}

// Is reports the ErrStopRun sentinel, so errors.Is works through wrapping.
//
// Is 报告 ErrStopRun 哨兵，使 errors.Is 穿透包装生效。
func (e *StopError) Is(target error) bool { return target == ErrStopRun }

// StopRun builds the control signal an interceptor returns to end the run
// orderly with the given reason.
//
// StopRun 构造拦截器返回、以给定原因有序结束运行的控制信号。
func StopRun(reason string) error { return &StopError{Reason: reason} }
