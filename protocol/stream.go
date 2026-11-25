package protocol

// StreamReader allows consuming streaming responses token by token.
//
// StreamReader 允许逐 token 消费流式响应。
type StreamReader interface {
	// Recv reads the next chunk. Returns io.EOF when the stream is complete.
	// Recv 读取下一个 chunk，流结束时返回 io.EOF。
	Recv() (*Message, error)
	// Close releases resources associated with the stream.
	// Close 释放流相关资源。
	Close() error
	// Done returns a channel that is closed when the stream has been fully consumed or closed.
	// This allows callers to select on stream completion without blocking on Recv.
	//
	// Done 返回在流消费完毕或关闭时触发的 channel，允许调用者无阻塞地等待流完成。
	Done() <-chan struct{}
}
