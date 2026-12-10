// Package utils 是工具面的共享抽屉：内置工具都用、但不属于任何一个工具的无状态辅助。
// 它有意是杂的——按主题拆到单一职责在这里只会制造更多的包，而不会让任何一个工具更清楚。
//
// # 它是什么
//
// 文件原子写与权限、文件锁、.gitignore 解析与匹配、文本/二进制判定、glob 匹配、
// 版本探测、工具结果的 JSON 格式、进程窗口隐藏。
//
// # 在项目中的位置
//
// tools 能力面的叶子子包。只依赖标准库。被 tools/native/*、extension/evolve 使用。
//
// # 开放的 API
//
//	WriteFileAtomic / FilePerm / DefaultPerm     原子写与权限
//	LockFile                                      进程内文件锁
//	ParseGitignore / LoadGitignore / Gitignore    .gitignore 规则
//	IsTextFile / IsBinaryFile / IsTextExt / TypeExts   文本与二进制判定
//	GlobMatch                                     ** glob 匹配
//	FileVersion / CheckVersion / StaleVersionError / IsStaleVersion   内容版本与过期判定
//	FormatResult / FormatError / ToolResult       工具结果的 JSON 形态
//	IOWorkers                                     文件读取的并发度
//	HideWindow                                    子进程不弹窗（Windows）
//
// # 怎么用
//
// 只被工具与扩展内部使用；使用方不直接接触。
package utils
