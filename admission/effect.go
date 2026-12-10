package admission

// Effect classifies the side effect of a tool call.
//
// Effect 分类工具调用的副作用。
type Effect int

const (
	// EffectRead reads files, search results, or environment data.
	// EffectRead 读取文件、搜索结果或环境数据。
	EffectRead Effect = 1 << iota
	// EffectWrite creates, modifies, moves, or deletes files.
	// EffectWrite 创建、修改、移动或删除文件。
	EffectWrite
	// EffectExec runs programs, scripts, or shell commands.
	// EffectExec 运行程序、脚本或 shell 命令。
	EffectExec
	// EffectNetwork makes network requests beyond the model itself.
	// EffectNetwork 发起模型本身之外的网络请求。
	EffectNetwork
	// EffectUserData reads or writes user-owned data.
	// EffectUserData 读写用户自有数据。
	EffectUserData
	// EffectEvolve rewrites the run's own capability set — installing or
	// removing a callable/interceptor. It is its own class because the locus
	// it changes (what the run can do next) differs from every ambient effect
	// above: a policy must be able to grant file edits while withholding
	// self-evolution, and audit must tell a capability change apart from a
	// filesystem or process change.
	//
	// EffectEvolve 改写运行自身的可调用集合——安装或卸载 callable/interceptor。
	// 它自成一类，因为它改变的作用域（运行下一步能做什么）区别于上面所有环境
	// 效应：策略必须能「允许改文件、但不许自进化」，审计也必须能把能力变更与
	// 文件系统/进程变更分开。
	EffectEvolve
)

// effectNames is the canonical effect→name table. It is the single source for
// naming (Effect.String), enumeration (EffectSet.AllEffects/Effects), and
// parsing (ParseEffect): adding an effect means adding one row here.
//
// effectNames 是规范的 效应→名字 表。它是命名（Effect.String）、枚举
// （EffectSet.AllEffects/Effects）与解析（ParseEffect）的单一来源：新增效应只需
// 在此加一行。
var effectNames = []struct {
	effect Effect
	name   string
}{
	{EffectRead, "read"},
	{EffectWrite, "write"},
	{EffectExec, "exec"},
	{EffectNetwork, "network"},
	{EffectUserData, "user_data"},
	{EffectEvolve, "evolve"},
}

// ParseEffect maps a canonical effect name to its effect. The bool is false for
// an unknown name; callers decide whether that is a contract error.
//
// ParseEffect 把规范效应名映射为效应。未知名字时 bool 为 false；由调用方决定
// 这是否是契约错误。
func ParseEffect(name string) (Effect, bool) {
	for _, en := range effectNames {
		if en.name == name {
			return en.effect, true
		}
	}
	return 0, false
}

// String returns the canonical name of a tool effect, the single source of
// the effect-to-string mapping (used by gate's CEL environment and the
// external module ABI alike).
//
// String 返回工具副作用的规范名，是副作用到字符串映射的单一来源（gate 的
// CEL 环境与外部模块 ABI 共用）。
func (e Effect) String() string {
	for _, en := range effectNames {
		if en.effect == e {
			return en.name
		}
	}
	return "unknown"
}
