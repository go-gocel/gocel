package contract

import (
	"context"
	"iter"

	"github.com/go-gocel/gocel/channel"
)

// FrameSource is the optional capability a Registrar exposes so a module
// bridge can observe a session's lifecycle frames. A registrar without it
// still supports registration; its modules simply receive no frame
// observations. It is optional (not part of Registrar) so isolated runtimes
// and test registrars stay free of the session's channel.
//
// FrameSource 是 Registrar 可选暴露的能力，使模块桥能观测会话的生命周期帧。
// 未实现它的注册器仍支持注册；其模块仅收不到帧观测。它是可选的（不属于
// Registrar），使隔离运行时与测试注册器无需持有会话通道。
//
// It names only what the observer reads — the event stream and its watermark —
// not the whole channel; the kernel's registrar satisfies it structurally.
//
// 它只命名观测者读取的东西——事件流与其水位——而非整个通道；内核的注册器在结构上
// 满足它。
type FrameSource interface {
	Events(ctx context.Context) iter.Seq[*channel.Event]
	Seq() uint64
}
