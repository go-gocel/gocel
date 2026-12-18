package react

import (
	"errors"
	"github.com/go-gocel/gocel/internal/session"
	"github.com/go-gocel/gocel/internal/toolexec"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/result"
)

func stopResult(produced []*model.Message, usage *model.TokenUsage, err error) *result.Result {
	var stop *toolexec.StopError
	if !errors.As(err, &stop) {
		return nil
	}
	reason := stop.Reason
	if reason == "" {
		reason = session.DefaultAbortReason
	}
	return runResult(produced, usage, result.TerminateAborted, session.AbortError(reason))
}

// runResult builds a result whose Messages are the run's trace and whose
// Content is its last assistant message.
func runResult(produced []*model.Message, usage *model.TokenUsage, reason result.TerminateReason, err error) *result.Result {
	return &result.Result{
		Content:    lastContent(produced),
		Messages:   produced,
		TokenUsage: usage,
		Reason:     reason,
		Err:        err,
	}
}

// lastContent returns the last assistant message's text content.
func lastContent(msgs []*model.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m != nil && m.Role == model.RoleAssistant && m.Content != "" {
			return m.Content
		}
	}
	return ""
}

// accumulateUsage adds one call's usage into the running total.
//
// The cache fields accumulate too: a turn that spans several calls must sum
// every call's cache traffic, or the reported hit rate would describe only the
// last call.
//
// accumulateUsage 把单次调用的用量累加进总计。
//
// 缓存字段同样累加：跨多次调用的一轮必须汇总每次的缓存流量，否则上报的命中率只描述
// 最后一次调用。
func accumulateUsage(total, add *model.TokenUsage) *model.TokenUsage {
	if add == nil {
		return total
	}
	if total == nil {
		return &model.TokenUsage{
			PromptTokens:     add.PromptTokens,
			CompletionTokens: add.CompletionTokens,
			TotalTokens:      add.TotalTokens,
			CacheReadTokens:  add.CacheReadTokens,
			CacheWriteTokens: add.CacheWriteTokens,
		}
	}
	total.PromptTokens += add.PromptTokens
	total.CompletionTokens += add.CompletionTokens
	total.TotalTokens += add.TotalTokens
	total.CacheReadTokens += add.CacheReadTokens
	total.CacheWriteTokens += add.CacheWriteTokens
	return total
}
