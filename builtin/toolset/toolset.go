package toolset

import (
	"time"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/native/edit"
	"github.com/go-gocel/gocel/native/find"
	"github.com/go-gocel/gocel/native/grep"
	"github.com/go-gocel/gocel/native/read"
	"github.com/go-gocel/gocel/native/shell"
	"github.com/go-gocel/gocel/native/write"
)

// DefaultShellTimeout bounds a shell command that does not declare its own
// timeout. It is generous enough for a build or test run and short enough that a
// wedged command does not hold the turn forever.
//
// DefaultShellTimeout 为未声明自身超时的 shell 命令设定上限。它足够宽松以容纳构建
// 或测试，又足够短，使卡住的命令不会永远占住本轮。
const DefaultShellTimeout = 60 * time.Second

// General returns the general-purpose tool set: read, write, edit, grep, find
// and a shell terminal with DefaultShellTimeout. The order is stable, so a
// caller may rely on it for display or for a diff of the offered tools.
//
// General 返回通用工具集：read、write、edit、grep、find，以及一个带
// DefaultShellTimeout 的 shell terminal。顺序稳定，故调用方可据此展示或对比工具清单。
func General() []contract.Callable {
	var tools []contract.Callable
	tools = append(tools, read.AllCallables()...)
	tools = append(tools, write.AllCallables()...)
	tools = append(tools, edit.AllCallables()...)
	tools = append(tools, grep.AllCallables()...)
	tools = append(tools, find.AllCallables()...)
	tools = append(tools, shell.AllCallables(shell.WithDefaultTimeout(DefaultShellTimeout))...)
	return tools
}
