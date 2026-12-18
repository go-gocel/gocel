// Package callable 把普通 Go 函数变成 extension.Callable：由函数签名推导 JSON Schema，
// 把参数 JSON 解码回 Go 值，再把返回值编码为工具结果。
//
// # 它是什么
//
// Go 函数 → 工具 的适配器，以及"资源解析函数"（由路径声明推出工具所触达的资源）。
//
// # 在项目中的位置
//
// toolexec 能力面的子包。依赖 extension、toolexec/funcspec、workspace/pathspec。
//
// # 开放的 API
//
//	New(name, fn, opts ...Option) (extension.Callable, error) / MustNew   由函数构造工具
//	FromFunc / MustFromFunc                                          同上，签名更宽松
//	Option / WithName / WithDescription / WithArgNames / WithArgDescs  命名与描述
//	WithEffect / WithEffects                                          声明副作用
//	WithKind / WithSource / WithTimeout                               种类、来源、超时
//	PathFromArg                                                       由参数名推出路径资源
//	ResourceFunc / Func                                               资源解析函数
//
// # 怎么用
//
//	read, _ := callable.New("read", func(ctx context.Context, run extension.Run, p string) (string, error) {...},
//	    callable.WithEffect(admission.EffectRead))
//
// 函数第二个参数必须是 extension.Run（或省略）。
package callable
