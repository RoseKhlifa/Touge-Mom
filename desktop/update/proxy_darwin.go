//go:build darwin

package update

import (
	"context"
	"net/url"
	"os/exec"
	"time"
)

// The proxy in macOS' network settings (System Settings → Network →
// Details → Proxies), which ClashX and the like set: scutil prints it.
// A proxy auto-config script is left out.
func osProxy(target *url.URL) *url.URL {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy").Output()
	if err != nil {
		return nil
	}
	list, bypass := scutilProxies(out)
	return pickProxy(target, list, bypass)
}
