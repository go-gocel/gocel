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

// modelRetryBackoff returns the wait before retry n (1-based). Tests may
// replace it to avoid sleeping.
//
// modelRetryBackoff 返回第 n 次重试（从 1 起）前的等待。测试可替换它以避免睡眠。
var modelRetryBackoff = func(attempt int) time.Duration {
	d := 250 * time.Millisecond << uint(attempt-1)
	if d > 2*time.Second {
		d = 2 * time.Second
	}
	return d
}

func retryableModelError(err error) bool {
	var me *model.ModelError
	return errors.As(err, &me) && me.Retryable
}

func waitModelRetry(ctx context.Context, attempt int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	d := modelRetryBackoff(attempt)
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

func emitModelRetry(runCtx runctx.RunContext, ctx context.Context, send func(*event.Frame), attempt int, err error) {
	logRun(runCtx, ctx, slog.LevelWarn, "model call retrying",
		slog.Int("retry", attempt),
		slog.Int("max_retries", maxModelRetries),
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
			"attempt":     attempt,
			"max_retries": maxModelRetries,
		},
	}))
}
