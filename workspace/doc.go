// Package workspace 回答一个问题：路径能去哪里。
//
// 它是一次运行的文件系统边界：会话的根目录、把模型给出的相对路径解析成根内的
// 绝对路径、以及越界策略（Containment）。它不回答"能不能读/写/执行"——那是
// admission 的 Policy 在准入点裁决的事。
//
// # 在项目中的位置
//
// 叶子模块：只依赖标准库。agent 把它装进运行；loop/runctx 把它交给工具；extension 的
// 文件工具经它解析路径。子包 pathspec 是工具侧的解析入口。
//
// # 提供的功能
//
//	Workspace        工作区契约（使用方只说这个接口）：
//	  .Root()          根目录的绝对路径
//	  .Resolve(rel)    把相对路径解析成根内的绝对路径；越界时返回 ErrEscape
//	  .Contains(p)     绝对路径 p 是否在根内
//	  .ExecDir()       默认执行目录（shell 的 cwd）
//	  .Containment()   当前的越界策略
//	  .ReadFS()        以根为基准的只读文件系统（fs.FS），给 io/fs 的调用方用
//	Containment     越界策略：
//	                  ContainRoot  路径必须留在根内（默认）
//	                  ContainNone  不检查越界（宿主显式放宽）
//	ErrEscape       路径越出根目录时 Resolve 返回的错误
//	Open            打开一个目录作为工作区，返回 Workspace；实现类型不导出
//	Option / WithContainment / WithExecDir   构造期选项：越界策略、默认执行目录
//
//	pathspec.Resolve(run, p)   工具侧入口：把模型给的路径（可带 "@" 前缀）经本轮
//	                           运行的工作区解析；未绑定工作区时原样返回
//	pathspec.Run               它对一轮运行所需的全部：Workspace()。声明在消费侧，
//	                           所以工具的路径辅助不依赖内核
//
// # 怎么用
//
// 宿主：ws, err := workspace.Open(dir, workspace.WithContainment(workspace.ContainRoot))，
// 交给 agent.WithWorkspace。工具：不要手工拼路径，调 pathspec.Resolve(runCtx, p)。
// 读写文件本身由调用方用标准库完成，工作区只保证路径在界内。
package workspace
