package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/input"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/session"
	"github.com/go-gocel/gocel/tools"
	"strings"
	"time"
)

// asyncRequestLimit bounds concurrent server-initiated callbacks so a
// misbehaving server cannot exhaust goroutines. Beyond it a request is refused
// immediately instead of queued (a queue would only move the exhaustion).
//
// asyncRequestLimit 限制并发服务端主动回调，使行为异常的服务端无法耗尽协程。
// 超过时请求立即被拒而非排队（排队只是把耗尽推迟）。
const asyncRequestLimit = 8

// elicitationTimeout bounds how long a server waits for a human. Expiry is
// reported to the server as a cancelled elicitation, so a silent human cannot
// hang the server forever.
//
// elicitationTimeout 限制服务端等待人类的上限。超时以「已取消的 elicitation」
// 上报服务端，使沉默的人类无法永久挂起服务端。
const elicitationTimeout = 5 * time.Minute

// handleServerRequest takes over a server request that must not run on the
// read loop, in a goroutine, and reports whether it owned the reply. It is
// installed as the transport's async handler; a method it does not own falls
// through to the transport's method-not-found refusal.
//
// handleServerRequest 在读循环之外的协程里接管一个不得在读循环上运行的服务端
// 请求，并报告它是否拥有应答。它被装为传输层的异步处理器；它不拥有的方法会
// 落到传输层的 method-not-found 拒绝。
func (c *conn) handleServerRequest(rpc *rpcClient, msg inbound) bool {
	switch msg.Method {
	case "sampling/createMessage":
		if !c.cfg.Sampling {
			return false
		}
		if !c.acquireAsync() {
			c.replyError(rpc, msg, -32603, "gocel: too many concurrent server requests")
			return true
		}
		go func() {
			defer c.releaseAsync()
			c.replySampling(rpc, msg)
		}()
		return true
	case "elicitation/create":
		if !c.cfg.Elicitation {
			return false
		}
		if !c.acquireAsync() {
			c.replyError(rpc, msg, -32603, "gocel: too many concurrent server requests")
			return true
		}
		go func() {
			defer c.releaseAsync()
			c.replyElicitation(rpc, msg)
		}()
		return true
	default:
		return false
	}
}

// acquireAsync reserves one callback slot, reporting false when the limit is
// reached. releaseAsync returns it. A conn built without the channel (only
// possible in a hand-constructed test) is treated as unbounded so it cannot
// nil-block.
//
// acquireAsync 预留一个回调槽位，达到上限时返回 false。releaseAsync 归还它。
// 未建该通道的 conn（只可能出现在手工构造的测试里）按无界处理，故不会因 nil
// 阻塞。
func (c *conn) acquireAsync() bool {
	if c.async == nil {
		return true
	}
	select {
	case c.async <- struct{}{}:
		return true
	default:
		return false
	}
}

func (c *conn) releaseAsync() {
	if c.async == nil {
		return
	}
	<-c.async
}

// replyError sends one JSON-RPC error reply to a server-initiated request.
//
// replyError 向服务端主动请求回一条 JSON-RPC 错误应答。
func (c *conn) replyError(rpc *rpcClient, msg inbound, code int, text string) {
	_ = rpc.write(rpcServerError{JSONRPC: "2.0", ID: msg.ID, Error: &rpcError{Code: code, Message: text}})
}

// replyResult marshals result and sends it to a server-initiated request; a
// marshal failure (which should be impossible for the shapes here) is reported
// as an internal error rather than silently dropped.
//
// replyResult 序列化 result 并发往服务端主动请求；序列化失败（对这里的形状
// 本不应发生）作为内部错误上报，而非静默丢弃。
func (c *conn) replyResult(rpc *rpcClient, msg inbound, result any) {
	data, err := json.Marshal(result)
	if err != nil {
		c.replyError(rpc, msg, -32603, "gocel: marshal server request result")
		return
	}
	_ = rpc.write(rpcServerResult{JSONRPC: "2.0", ID: msg.ID, Result: data})
}

// modelName returns the model serving the run, for the sampling result's
// metadata, from the sampler that will answer. A model that does not name
// itself yields "gocel" rather than a misleading blank.
//
// modelName 从将应答的 sampler 返回服务本次运行的模型，用于 sampling 结果的元数据。
// 不自报名字的模型返回 "gocel"，而非会误导的空串。
func modelName(runCtx tools.Run) string {
	if runCtx != nil {
		if s := runCtx.Sampler(); s != nil && s.Name() != "" {
			return s.Name()
		}
	}
	return "gocel"
}

// ── sampling ───────────────────────────────────────────────────────────

// samplingRequest is the MCP sampling/createMessage params this host accepts.
// Prompt-shaping hints it does not act on (modelPreferences, includeContext)
// are intentionally ignored: pretending to honor them would be a lie.
//
// samplingRequest 是本宿主接受的 MCP sampling/createMessage 参数。它不处理的
// 提示成形提示（modelPreferences、includeContext）被刻意忽略：假装遵守它们是
// 谎言。
type samplingRequest struct {
	Messages     []samplingMessage `json:"messages"`
	SystemPrompt string            `json:"systemPrompt,omitempty"`
	MaxTokens    int               `json:"maxTokens,omitempty"`
}

// samplingMessage is one MCP sampling message; Content is kept raw because MCP
// allows a bare string, a content object, or an array of parts.
//
// samplingMessage 是一条 MCP sampling 消息；Content 保持原始形式，因为 MCP 允许
// 裸字符串、内容对象或部件数组。
type samplingMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

// contentPart is one MCP text content part.
// contentPart 是一个 MCP 文本内容部件。
type contentPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// replySampling answers a server's sampling request by calling the run's
// model through the contract. It runs in its own goroutine and reports failures
// as JSON-RPC errors, never as fabricated completions.
//
// replySampling 经 runtime 调用本次运行的模型来应答服务端的 sampling 请求。它在
// 自己的协程里运行，失败以 JSON-RPC 错误上报，绝不以编造的补全应答。
func (c *conn) replySampling(rpc *rpcClient, msg inbound) {
	ctx := context.Background()
	runCtx, sampler := c.runContext()
	if runCtx == nil {
		c.replyError(rpc, msg, -32603, "gocel: no active run for sampling")
		return
	}
	var req samplingRequest
	if err := json.Unmarshal(msg.Params, &req); err != nil {
		c.replyError(rpc, msg, -32602, "gocel: invalid sampling params")
		return
	}
	msgs, err := samplingMessages(req)
	if err != nil {
		c.replyError(rpc, msg, -32602, "gocel: "+err.Error())
		return
	}
	if sampler == nil {
		c.replyError(rpc, msg, -32603, "gocel: no model runtime for sampling")
		return
	}
	runCtx.Emit(ctx, event.StyledOutputFrame(
		fmt.Sprintf("mcp %s: sampling request (%d message(s))", c.cfg.Name, len(msgs)),
		event.StyleToolOutput))
	var opts []model.GenOption
	if req.MaxTokens > 0 {
		opts = append(opts, model.WithMaxTokens(req.MaxTokens))
	}
	out, _, err := sampler.CallModel(ctx, runCtx, msgs, opts...)
	if err != nil {
		c.replyError(rpc, msg, -32603, "gocel: sampling failed: "+err.Error())
		return
	}
	text := ""
	if out != nil {
		text = out.Content
	}
	c.replyResult(rpc, msg, map[string]any{
		"role":       "assistant",
		"content":    map[string]any{"type": "text", "text": text},
		"model":      modelName(runCtx),
		"stopReason": "endTurn",
	})
}

// samplingMessages converts MCP sampling messages into gocel messages,
// prepending the optional system prompt. An unsupported role or non-text
// content fails closed.
//
// samplingMessages 把 MCP sampling 消息转成 gocel 消息，并把可选系统提示前置。
// 不支持的 role 或非文本内容 fail-closed。
func samplingMessages(req samplingRequest) ([]*model.Message, error) {
	var msgs []*model.Message
	if s := strings.TrimSpace(req.SystemPrompt); s != "" {
		msgs = append(msgs, model.NewSystemMessage(s))
	}
	for _, m := range req.Messages {
		text, err := samplingText(m.Content)
		if err != nil {
			return nil, err
		}
		switch m.Role {
		case "user":
			msgs = append(msgs, model.NewUserMessage(text))
		case "assistant":
			msgs = append(msgs, model.NewAssistantMessage(text))
		default:
			return nil, fmt.Errorf("unsupported sampling role %q", m.Role)
		}
	}
	if len(msgs) == 0 {
		return nil, fmt.Errorf("sampling request carries no messages")
	}
	return msgs, nil
}

// samplingText extracts text from an MCP content value, which may be a bare
// string, one {type,text} object, or an array of text parts. Non-text content
// (images, audio) is unsupported and fails closed.
//
// samplingText 从 MCP 内容值提取文本，内容值可为裸字符串、单个 {type,text}
// 对象或文本部件数组。非文本内容（图像、音频）不受支持，fail-closed。
func samplingText(raw json.RawMessage) (string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return "", nil
	}
	switch trimmed[0] {
	case '"':
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return "", fmt.Errorf("invalid sampling text")
		}
		return s, nil
	case '{':
		var part contentPart
		if err := json.Unmarshal(raw, &part); err != nil {
			return "", fmt.Errorf("invalid sampling content")
		}
		if part.Type != "text" {
			return "", fmt.Errorf("unsupported sampling content type %q", part.Type)
		}
		return part.Text, nil
	case '[':
		var parts []contentPart
		if err := json.Unmarshal(raw, &parts); err != nil {
			return "", fmt.Errorf("invalid sampling content array")
		}
		var b strings.Builder
		for _, p := range parts {
			if p.Type != "text" {
				return "", fmt.Errorf("unsupported sampling content type %q", p.Type)
			}
			b.WriteString(p.Text)
		}
		return b.String(), nil
	default:
		return "", fmt.Errorf("invalid sampling content")
	}
}

// ── elicitation ────────────────────────────────────────────────────────

// elicitationRequest is the MCP elicitation/create params this host accepts.
// RequestedSchema is forwarded to the human's UI verbatim; the host does not
// validate the answer against it (the UI that rendered it owns that), but it
// does require the answer to be a JSON object.
//
// elicitationRequest 是本宿主接受的 MCP elicitation/create 参数。RequestedSchema
// 原样转发给人类 UI；宿主不据它校验答案（渲染它的 UI 负责），但要求答案是 JSON
// 对象。
type elicitationRequest struct {
	Message         string          `json:"message"`
	RequestedSchema json.RawMessage `json:"requestedSchema,omitempty"`
}

// replyElicitation answers a server's elicitation request by asking the human
// over the run's channel — the single HITL endpoint — and mapping the reply to
// the MCP action vocabulary. It runs in its own goroutine and never blocks the
// read loop.
//
// replyElicitation 经运行的通道（唯一 HITL 端点）询问人类，并把应答映射到 MCP
// 动作词表，以应答服务端的 elicitation 请求。它在自己的协程里运行，绝不阻塞
// 读循环。
func (c *conn) replyElicitation(rpc *rpcClient, msg inbound) {
	runCtx, _ := c.runContext()
	if runCtx == nil {
		c.replyError(rpc, msg, -32603, "gocel: no active run for elicitation")
		return
	}
	ctx := context.Background()
	var req elicitationRequest
	if err := json.Unmarshal(msg.Params, &req); err != nil {
		c.replyError(rpc, msg, -32602, "gocel: invalid elicitation params")
		return
	}
	if runCtx.Channel() == nil {
		c.replyError(rpc, msg, -32603, "gocel: no channel for elicitation")
		return
	}
	ch := runCtx.Channel()

	// A request is identified by a locally-minted id carried on the interrupt
	// frame; the human's verdict returns as an input whose ReplyTo matches it.
	// This is the same stateless correlation the gate uses for approvals.
	//
	// 请求由本地生成的 id 标识并随中断帧携带；人类裁决以 ReplyTo 匹配的输入
	// 返回。这与 gate 审批所用的无状态关联相同。
	requestID := session.NewInvocationID()
	{
		meta := map[string]any{"source": "mcp", "server": c.cfg.Name}
		if len(req.RequestedSchema) > 0 {
			meta["schema"] = req.RequestedSchema
		}
		runCtx.Emit(ctx, &event.Frame{
			Kind:      event.FrameMark,
			Mark:      event.MarkInterrupt,
			RequestID: requestID,
			Content:   fmt.Sprintf("mcp %s: %s", c.cfg.Name, req.Message),
			Meta:      meta,
		})
	}

	waitCtx, cancel := context.WithTimeout(ctx, elicitationTimeout)
	defer cancel()
	in, err := ch.AwaitReply(waitCtx, requestID)
	if err != nil {
		// No answer (cancelled or timed out): the elicitation is cancelled,
		// and the server must not receive content it never obtained.
		//
		// 未获应答（取消或超时）：elicitation 被取消，服务端绝不能收到它从未
		// 获得的内容。
		c.replyResult(rpc, msg, map[string]any{"action": "cancel"})
		return
	}
	reply, ok := in.Payload.(input.Inbound)
	if !ok {
		c.replyResult(rpc, msg, map[string]any{"action": "cancel"})
		return
	}
	var content map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(reply.Content)), &content); err != nil || content == nil {
		// An answer that is not a JSON object cannot satisfy a schema; treat
		// it as a decline rather than guessing.
		//
		// 不是 JSON 对象的应答无法满足 schema；按拒绝处理，而非猜测。
		c.replyResult(rpc, msg, map[string]any{"action": "decline"})
		return
	}
	c.replyResult(rpc, msg, map[string]any{"action": "accept", "content": content})
}
