//go:build !ipv6_proxy_lite

package registry

import (
	"github.com/wangwanjie/gately/internal/module"
	"github.com/wangwanjie/gately/internal/modules/portforward"
)

func init() {
	register(part{id: portforward.ID, order: order(portforward.ID), create: func(*wiring) module.Module { return portforward.New() }})
}
