package react

import (
	"context"
	"errors"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/model"
	"log/slog"
	"time"
)

// maxModelRetries is how many additional attempts a retryable model failure
// gets after the initial call. Total attempts = maxModelRetries + 1.
//
// maxModelRetries 是可重试模型失败在首次调用之后获得的额外尝试次数。
// 总尝试次数 = maxModelRetries + 1。
const maxModelRetries = 3

type modelRetryPolicy struct {
	maxRetries int
	backoff    func(attempt int) time.Duration
}

var defaultModelRetryPolicy = modelRetryPolicy{
	maxRetries: maxModelRetries,
	backoff: func(attempt int) time.Duration {
		d := 250 * time.Millisecond << uint(attempt-1)
		if d > 2*time.Second {
			d = 2 * time.Second
		}
		return d
	},
}

func retryableModelError(err error) bool {
	var me *model.ModelError
	return errors.As(err, &me) && me.Retryable
}

func waitModelRetry(ctx context.Context, attempt int, backoff func(int) time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	d := backoff(attempt)
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// emitModelRetry publishes a retry notice before the next attempt starts. When
// a stream failed after emitting partial tokens, the notice marks
// discard_partial_output so consumers can discard/replace the failed
// attempt's output rather than concatenating a duplicate transcript.
//
// emitModelRetry 在下次尝试开始前发布重试通知。当流在已发出部分 token 后失败
// 时，通知标记 discard_partial_output，使消费方能丢弃/替换失败尝试的输出，而
// 不是拼接出重复文本。
func emitModelRetry(runCtx runctx.RunContext, ctx context.Context, send func(*event.Frame), attempt, maxRetries int, err error) {
	logRun(runCtx, ctx, slog.LevelWarn, "model call retrying",
		slog.Int("retry", attempt),
		slog.Int("max_retries", maxRetries),
		slog.Any(obs.KeyError, err.Error()))
	if send == nil {
		return
	}
	send(event.NoticeFrame(&event.Notice{
		Kind:   event.NoticeModelRetry,
		Status: "retrying",
		Label:  "model call",
		At:     time.Now(),
		Err:    err.Error(),
		Meta: map[string]any{
			"attempt":                attempt,
			"max_retries":            maxModelRetries,
			"discard_partial_output": true,
		},
	}))
}
