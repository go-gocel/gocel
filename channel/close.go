package channel

// Close 终止通道：迭代器排空后结束，等待者以 ErrChannelClosed 醒来。幂等。
func (c *pipe) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	c.closeOnce.Do(func() { close(c.closeCh) })
	return nil
}
