// Package pathspec 是工具侧的路径解析入口：模型给的路径经本轮运行的工作区解析为
// 根内的绝对路径，并强制越界策略。工具从不手工拼路径。
//
// # 它是什么
//
// 路径解析（可带 "@" 前缀），绑定到运行的工作区。
//
// # 在项目中的位置
//
// workspace 能力面的子包。依赖 workspace。
//
// # 开放的 API
//
//	Resolve(run Run, p string) (string, error)   解析并校验越界；未绑定工作区时原样返回
//	Run                                          它对一轮运行所需的全部：Workspace()
//
// # 怎么用
//
//	abs, err := pathspec.Resolve(runCtx, args.Path)
package pathspec
