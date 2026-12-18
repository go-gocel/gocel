package window

import (
	"context"
	"errors"

	"github.com/go-gocel/gocel/model"
)

// SummarizeWith returns the default summarizer: it asks m to compress the
// dropped messages, using the compaction prompt and carrying the previous
// summary forward. The call bypasses the interceptor chain — it is not part
// of any turn, so it is neither observed nor accounted in a turn's usage,
// and cancelling a run does not cancel an in-flight summary.
//
// SummarizeWith 返回默认摘要器：用压缩提示词请 m 把被裁消息压成摘要，并承接上一份
// 摘要。该调用绕过拦截器链——它不属于任何一轮，故不被观测、不计入某轮用量，取消
// 运行也不会取消进行中的摘要。
func SummarizeWith(m model.ChatModel) Summarizer {
	return func(dropped []*model.Message, previous string) (string, error) {
		msgs := []*model.Message{
			model.NewSystemMessage(CompactionSystemPrompt()),
			model.NewUserMessage(CompactionRequest(dropped, previous)),
		}
		resp, _, err := m.Generate(context.Background(), msgs)
		if err != nil {
			return "", err
		}
		if resp == nil || resp.Content == "" {
			return "", errors.New("window: conversation summary: model returned no content")
		}
		return resp.Content, nil
	}
}
