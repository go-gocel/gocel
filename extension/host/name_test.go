package host

import (
	"testing"
)

func TestSanitizeName(t *testing.T) {
	cases := map[string]string{"a/b": "a_b", "ok-name_1": "ok-name_1", "x y": "x_y", "": "", "a.b": "a_b"}
	for in, want := range cases {
		if got := SanitizeName(in); got != want {
			t.Fatalf("SanitizeName(%q) = %q, want %q", in, got, want)
		}
	}
}
