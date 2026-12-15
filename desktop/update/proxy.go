package update

import (
	"bufio"
	"bytes"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// The program reaches its update mirrors the way the student's browser
// does: many students in China set a proxy in the system's settings, which
// Go's own HTTP client does not read.

// systemProxy is the proxy the system's settings name for target, nil to
// connect directly (osProxy); tests replace it.
var systemProxy = osProxy

// proxyKeep is how long proxyFor remembers the system's answer for a host.
const proxyKeep = 5 * time.Minute

type proxyAnswer struct {
	proxy *url.URL
	at    time.Time
}

var (
	proxiesMu sync.Mutex
	proxies   = map[string]proxyAnswer{}
)

// proxyFor is the proxy to reach address through: the one the environment
// names (HTTPS_PROXY and the like), else the system's; nil to connect
// directly. Neither names one for the computer itself.
func proxyFor(address string) *url.URL {
	target, err := url.Parse(address)
	if err != nil || target.Host == "" {
		return nil
	}
	if proxy, err := http.ProxyFromEnvironment(&http.Request{URL: target}); err == nil && proxy != nil {
		return proxy
	}
	key := strings.ToLower(target.Scheme + "://" + target.Host)
	proxiesMu.Lock()
	answer, ok := proxies[key]
	proxiesMu.Unlock()
	if ok && time.Since(answer.at) < proxyKeep {
		return answer.proxy
	}
	proxy := systemProxy(target)
	proxiesMu.Lock()
	proxies[key] = proxyAnswer{proxy: proxy, at: time.Now()}
	proxiesMu.Unlock()
	return proxy
}

func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// pickProxy chooses target's proxy from a proxy list as Windows writes it,
// "host:port" for every scheme or "http=host:port;https=host:port", and a
// bypass list such as "<local>;*.example.com;192.168.*"; nil to connect
// directly.
func pickProxy(target *url.URL, list, bypass string) *url.URL {
	host := strings.ToLower(target.Hostname())
	if host == "" || loopback(host) {
		return nil
	}
	hostPort := strings.ToLower(target.Host)
	for _, rule := range splitProxyList(bypass) {
		if rule == "<local>" {
			if !strings.Contains(host, ".") && net.ParseIP(host) == nil {
				return nil
			}
			continue
		}
		if wildcard(strings.ToLower(rule), host) || wildcard(strings.ToLower(rule), hostPort) {
			return nil
		}
	}
	scheme := strings.ToLower(target.Scheme)
	var every *url.URL
	for _, entry := range splitProxyList(list) {
		name, address, named := strings.Cut(entry, "=")
		if !named {
			name, address = "", entry
		}
		proxy := proxyAddress(address)
		if proxy == nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(name)) {
		case scheme:
			return proxy
		case "":
			if every == nil {
				every = proxy
			}
		}
	}
	return every
}

func splitProxyList(list string) []string {
	return strings.FieldsFunc(list, func(r rune) bool { return r == ';' || r == ',' || r == ' ' || r == '\t' || r == '\r' || r == '\n' })
}

// proxyAddress reads "host:port" or "http://host:port" as an HTTP proxy.
func proxyAddress(address string) *url.URL {
	address = strings.TrimSpace(address)
	if address == "" {
		return nil
	}
	if !strings.Contains(address, "://") {
		address = "http://" + address
	}
	proxy, err := url.Parse(address)
	if err != nil || proxy.Host == "" || (proxy.Scheme != "http" && proxy.Scheme != "https") || (proxy.Path != "" && proxy.Path != "/") {
		return nil
	}
	proxy.Path = ""
	return proxy
}

// wildcard matches s against pattern, where * stands for any run of
// characters and ? for one.
func wildcard(pattern, s string) bool {
	p, i, star, mark := 0, 0, -1, 0
	for i < len(s) {
		switch {
		case p < len(pattern) && (pattern[p] == '?' || pattern[p] == s[i]):
			p++
			i++
		case p < len(pattern) && pattern[p] == '*':
			star, mark = p, i
			p++
		case star >= 0:
			p = star + 1
			mark++
			i = mark
		default:
			return false
		}
	}
	for p < len(pattern) && pattern[p] == '*' {
		p++
	}
	return p == len(pattern)
}

// scutilProxies turns what macOS' scutil --proxy prints into a proxy list
// and a bypass list as Windows writes them.
func scutilProxies(out []byte) (list, bypass string) {
	values := map[string]string{}
	var exceptions []string
	inExceptions := false
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		key, value, ok := strings.Cut(line, " : ")
		switch {
		case inExceptions && line == "}":
			inExceptions = false
		case inExceptions && ok:
			exceptions = append(exceptions, strings.TrimSpace(value))
		case ok && strings.TrimSpace(key) == "ExceptionsList":
			inExceptions = true
		case ok:
			values[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	var entries []string
	for _, scheme := range []struct{ name, key string }{{"http", "HTTP"}, {"https", "HTTPS"}} {
		if values[scheme.key+"Enable"] == "1" && values[scheme.key+"Proxy"] != "" && values[scheme.key+"Port"] != "" {
			entries = append(entries, scheme.name+"="+values[scheme.key+"Proxy"]+":"+values[scheme.key+"Port"])
		}
	}
	return strings.Join(entries, ";"), strings.Join(exceptions, ";")
}
