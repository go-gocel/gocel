package channel

import (
	"time"

	"github.com/go-gocel/gocel/admission"
)

// OutputStyle is a pure rendering hint for a FrameOutput frame: how a client
// should render the content (thought vs message vs tool output). It is NOT a
// model-feedback boundary — the engine's internal message list is the
// authoritative feedback source. Consumers render Content verbatim; Style
// only picks a font/color/block kind.
//
// OutputStyle 是 FrameOutput 帧的纯渲染提示：客户端如何渲染内容（思考 vs 消息
// vs 工具输出）。它不是回喂模型的边界——引擎内部消息列表才是权威回喂源。消费
// 方原样渲染 Content；Style 只选择字体/颜色/块种类。
type OutputStyle string

const (
	// StyleText is plain assistant output (a normal message chunk).
	// StyleText 是普通 assistant 输出（普通消息块）。
	StyleText OutputStyle = "text"
	// StyleReasoning is model reasoning content (a thought chunk).
	// StyleReasoning 是模型思考内容（思考块）。
	StyleReasoning OutputStyle = "reasoning"
	// StyleToolOutput is tool stdout/stderr (a monospace block).
	// StyleToolOutput 是工具 stdout/stderr（等宽块）。
	StyleToolOutput OutputStyle = "tool_output"
)

