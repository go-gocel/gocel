package protocol

// CloneMessage creates a deep copy of a Message.
// CloneMessage 创建 Message 的深拷贝。
func CloneMessage(m *Message) *Message {
	if m == nil {
		return nil
	}
	tcs := make([]Call, len(m.ToolCalls))
	for i, tc := range m.ToolCalls {
		tcs[i] = tc
		if tc.Index != nil {
			idx := *tc.Index
			tcs[i].Index = &idx
		}
	}
	meta := make(map[string]any, len(m.Meta))
	for k, v := range m.Meta {
		meta[k] = v
	}
	return &Message{
		Role:             m.Role,
		Content:          m.Content,
		ContentParts:     cloneContentParts(m.ContentParts),
		ReasoningContent: m.ReasoningContent,
		ToolCalls:        tcs,
		ToolCallID:       m.ToolCallID,
		ToolName:         m.ToolName,
		Meta:             meta,
	}
}

// CloneMessages creates a deep copy of a message slice.
// CloneMessages 创建消息切片的深拷贝。
func CloneMessages(msgs []*Message) []*Message {
	if msgs == nil {
		return nil
	}
	result := make([]*Message, len(msgs))
	for i, m := range msgs {
		result[i] = CloneMessage(m)
	}
	return result
}
