package window

import (
	"context"
	"fmt"
	"sync"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
	
)

func (w *Window) Context(context.Context) []*protocol.Message {
	w.mu.RLock()
	defer w.mu.RUnlock()

	kept := w.all[w.kept:]
	// One extra slot for the system charter (always), plus room for a
	// checkpoint summary or elision note when applicable.
	//
	// 一个额外的槽位给系统宪章（始终），再加给检查点摘要或省略说明的槽位。
	out := make([]*protocol.Message, 0, len(kept)+2)

	// The system charter is framing, not transcript. It is always first so
	// providers that require system instructions up front see it there, and
	// so the memory injector (InsertContext) naturally places the memory
	// block right after it.
	//
	// 系统宪章是框架而非轨迹。它恒在首位，使要求系统指令在前的提供方能在该位
	// 置看到它，也使记忆注入器（InsertContext）自然地把记忆块放在它之后。
	if w.systemPrompt != "" {
		out = append(out, protocol.NewSystemMessage(w.systemPrompt))
	}

	// The checkpoint is what the model gets when rounds were summarized: it
	// carries what those rounds said, where the bare note only says how many
	// were dropped.
	//
	// 轮次被摘要时，模型拿到的就是检查点：它携带了那些轮次说了什么，而朴素说明只
	// 说有多少被丢掉。
	if w.checkpoint != nil && w.checkpoint.Summary != "" {
		out = append(out, &protocol.Message{
			Role:    protocol.RoleSystem,
			Content: w.checkpoint.Summary,
		})
	} else if w.elided > 0 {
		out = append(out, &protocol.Message{
			Role:    protocol.RoleSystem,
			Content: w.noteText(),
		})
	}
	return append(out, kept...)
}

// noteText is the elision note. It has two forms because there are two
// situations, and only one of them is "we trimmed": when even the floor cannot
// fit, the note must say the context still overruns, otherwise the model and the
// operator are both told the window was brought under control when it was not.
//
// noteText 是省略说明。它有两种形式，因为有两种情形，而只有一种是「我们裁剪了」：
// 连下限都放不下时，说明必须承认上下文仍然超限，否则模型与操作者都会被告知窗口已被
// 控制住，而事实并非如此。

func (w *Window) Transcript() []*protocol.Message {
	w.mu.RLock()
	defer w.mu.RUnlock()
	out := make([]*protocol.Message, len(w.all))
	copy(out, w.all)
	return out
}

