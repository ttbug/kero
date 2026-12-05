package settings

import "kero/internal/netproxy"

func init() {
	netproxy.SetSource(func() netproxy.Config { return Load().Proxy })
}
