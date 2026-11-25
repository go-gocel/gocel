package protocol

import (
	"crypto/rand"
	"fmt"
	mathrand "math/rand"
)

// SessionID generates a unique session identifier using crypto/rand.
// Falls back to math/rand uint64 on read failure.
//
// SessionID 使用 crypto/rand 生成唯一会话标识符。
func SessionID() string { return newID("sess_") }

// NewInvocationID generates a unique invocation identifier. It is the
// correlation id stamped on a run's requests, marks and replies (approval
// round-trips, abort) — minted by the runtime for each execution and by
// callers that need a request id outside a run.
//
// NewInvocationID 生成唯一调用标识：运行请求、标记与回复的关联 id——由
// runtime 为每次执行加盖，也供运行外需要请求 id 的调用方铸造。
func NewInvocationID() string { return newID("inv_") }

// newID mints a prefixed random identifier — the single source for every
// correlation id in the protocol (sessions, invocations, requests). 8 bytes
// from crypto/rand; math/rand fallback on read failure.
//
// newID 生成带前缀的随机标识——协议内所有关联 id（会话、调用、请求）的
// 单一来源。取 crypto/rand 8 字节，读取失败时退化为 math/rand。
func newID(prefix string) string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%s%x", prefix, mathrand.Uint64())
	}
	return fmt.Sprintf("%s%x", prefix, b)
}
