package protocol

import "strings"

// AgentNameFromRunPath returns the final "/"-separated segment of a run path.
// The framework no longer nests runs, so a run's path equals its agent name;
// the projection still takes the last segment so a host that composes paths
// itself (e.g. an orchestrator prefixing a subagent) gets the same answer.
//
// It is the single implementation of the run-path → agent-name derivation; the
// run path is defined here (Frame.RunPath, Inbound.RunPath), so its projection
// lives here too.
//
// AgentNameFromRunPath 返回 run path 以 "/" 分隔的末段。框架不再嵌套运行，故运行
// 的 path 等于其 agent 名；该投影仍取末段，使自行组合 path 的宿主（如给子 agent
// 加前缀的编排器）得到同一答案。
//
// 它是「run path → agent 名」推导的唯一实现；run path 定义于此
// （Frame.RunPath、Inbound.RunPath），其投影也在此。
func AgentNameFromRunPath(path string) string {
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		return path[i+1:]
	}
	return path
}
