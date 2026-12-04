//go:build ipv6_proxy_lite

package registry

import (
	"slices"
	"testing"
)

func TestProxyLiteModules(t *testing.T) {
	if want := []string{"ddns", "ssl", "webservice"}; !slices.Equal(Built(), want) {
		t.Fatalf("精简版模块 = %v，期望 %v", Built(), want)
	}
	if !slices.ContainsFunc(Absent(), func(c Info) bool { return c.ID == "portforward" }) {
		t.Fatal("精简版应使用已有的缺失模块逻辑处理端口转发")
	}
	if want := []string{"ssl"}; !slices.Equal(Requires()["webservice"], want) {
		t.Fatalf("Web 服务依赖 = %v，期望 %v", Requires()["webservice"], want)
	}
}
