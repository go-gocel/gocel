package bundled_test

import (
	"context"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/extension/host/bundled"
	"github.com/go-gocel/gocel/protocol"
)

// TestRegistryHoldsEveryBundledHost pins the catalogue: dropping one host from
// the bundle would silently turn it into "no compiler registered".
//
// TestRegistryHoldsEveryBundledHost 钉住目录：从捆绑中漏掉一个宿主会让它悄悄变成
// "no compiler registered"。
func TestRegistryHoldsEveryBundledHost(t *testing.T) {
	hosts := bundled.Registry()
	for _, h := range []protocol.Host{
		protocol.HostWasm,
		protocol.HostLua,
		protocol.HostJSONRPC,
		protocol.HostMCP,
		protocol.HostSkill,
	} {
		// An unknown host is the only "no compiler" signal the registry
		// exposes; a malformed blob failing later still proves registration.
		//
		// 未知宿主是注册表暴露的唯一"无编译器"信号；畸形代码块随后失败仍证明已注册。
		_, err := hosts.Compile(context.Background(), nil, h, []byte("not a valid blob"))
		if err != nil && strings.Contains(err.Error(), "no compiler registered") {
			t.Fatalf("host %q is not registered in the bundle", h)
		}
	}
}

// TestRegistryIsFreshPerCall guards against a shared registry that would leak
// registrations between callers.
//
// TestRegistryIsFreshPerCall 防止共享注册表在调用方之间泄漏注册。
func TestRegistryIsFreshPerCall(t *testing.T) {
	first := bundled.Registry()
	second := bundled.Registry()
	if first == second {
		t.Fatal("Registry must return a new registry on each call")
	}
}

// TestEveryBundledHostDescribesItsBlob pins the invariant that makes a host
// usable: a registered host always carries a blob description, so the model can
// always learn how to encode it. It iterates the registry rather than naming
// the five hosts, so a sixth host that forgets its description fails here.
//
// TestEveryBundledHostDescribesItsBlob 锁定使宿主可用的不变量：已注册宿主必带 blob
// 描述，故模型总能学到如何编码它。它遍历注册表而非点名五个宿主，故忘记写描述的
// 第六个宿主会在此失败。
func TestEveryBundledHostDescribesItsBlob(t *testing.T) {
	specs := bundled.Registry().Specs()
	if len(specs) == 0 {
		t.Fatal("bundled registry has no hosts")
	}
	for _, s := range specs {
		if strings.TrimSpace(s.Blob) == "" {
			t.Errorf("host %q registers no blob description; the model cannot learn how to install it", s.Tag)
		}
	}
}
