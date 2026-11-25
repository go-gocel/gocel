package protocol

import "testing"

// TestAgentNameFromRunPath pins the run-path → agent-name derivation: the last
// "/"-separated segment, with a root path returned whole and an empty path
// yielding an empty name.
func TestAgentNameFromRunPath(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"", ""},
		{"root", "root"},
		{"root/child", "child"},
		{"root/child/grandchild", "grandchild"},
		{"root/", ""},
	}
	for _, c := range cases {
		if got := AgentNameFromRunPath(c.path); got != c.want {
			t.Errorf("AgentNameFromRunPath(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}
