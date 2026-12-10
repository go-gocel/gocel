// Package extension/dsl 是写扩展的人用的 DSL：几行代码把 Go 函数、现成工具与钩子
// 组装成一个 extension/contract.Extension。根门面 gocel 以别名重新导出这里的一切。
//
// # 它是什么
//
// 扩展作者的语言：Ext / Define / Use / Hook / Desc。
//
// # 在项目中的位置
//
// extension 能力面的子包。依赖 extension/contract 与 tools/callable。
//
// # 开放的 API
//
//	Ext(name, opts ...ExtOption) contract.Extension   组装一个扩展
//	ExtOption                                          Ext 的选项类型
//	Define(name, fn any, opts ...DefineOption) ExtOption   由 Go 函数声明一个工具
//	DefineOption / Desc(desc)                          Define 的选项（描述等）
//	Use(c tools.Callable) ExtOption                    加入一个现成的工具
//	Hook(fn HookFunc) ExtOption                        加入一个拦截钩子
//	HookFunc(ctx, *CallView) error / CallView          钩子的形状与它看到的调用视图
//
// # 怎么用
//
//	ext := gocel.Ext("my", gocel.Define("greet", greet, gocel.Desc("打招呼")),
//	    gocel.Use(read.Tools()[0]), gocel.Hook(func(ctx context.Context, v *gocel.CallView) error { return nil }))
//	a, _ := gocel.New(gocel.WithModel(m), gocel.With(ext))
package dsl
