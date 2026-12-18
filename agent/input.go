package agent

import "github.com/go-gocel/gocel/model"

// Input is one turn's input: the new user messages plus the per-turn
// settings. A zero field falls back to the agent's configuration; the
// configuration fills what the input left unset.
//
// Input 是一轮的输入：新的用户消息与逐轮设置。零值字段回落到 agent 的配置；输入
// 未设的由配置填补。
type Input struct {
	// Messages are this turn's new user messages.
	// Messages 是本轮新的用户消息。
	Messages []*model.Message

	// SystemPrompt overrides the agent's charter for this turn.
	// SystemPrompt 本轮覆盖 agent 的宪章。
	SystemPrompt string

	// StreamMode requests per-token streaming generation.
	// StreamMode 请求逐 token 流式生成。
	StreamMode bool

	// MaxSteps caps steps for this turn; <= 0 uses the agent's setting.
	// MaxSteps 限制本轮步数；<= 0 使用 agent 的设置。
	MaxSteps int

	// Meta carries host-specific values the framework does not interpret.
	// Meta 携带宿主自定义、框架不解释的值。
	Meta map[string]any
}
