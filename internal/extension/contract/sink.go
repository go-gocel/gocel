package contract

import (
	"context"
	"github.com/go-gocel/gocel/internal/tools"
)

// CallableSink is the consumer-side port a compiled extension uses to hot-
// refresh its callable catalog (e.g. MCP tools/list_changed). It is defined
// here, in L1, next to the Extension/Registrar contracts, because the
// mechanism layer must depend on the contract, not the other way around;
// the installing party is the implementation.
//
// CallableSink 是编译后扩展用于热刷新可调用目录（如 MCP tools/list_changed）的
// 消费者侧端口。它定义在此处（L1），与 Extension/Registrar 契约同层，因为机制层
// 必须依赖契约而非反向；实现是安装方。
type CallableSink interface {
	// ReplaceExtensionCallables atomically replaces the callable membership of
	// the named extension, dropping callables it no longer exposes.
	//
	// ReplaceExtensionCallables 原子替换具名扩展的可调用成员，丢弃它不再暴露的
	// 可调用。
	ReplaceExtensionCallables(ctx context.Context, name string, callables []tools.Callable) error
}
