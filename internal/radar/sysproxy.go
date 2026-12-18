package radar

import (
	"context"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// ProxyDetectResult holds the detected system proxy URL and its source.
type ProxyDetectResult struct {
	ProxyURL string `json:"proxy_url"`
	Source   string `json:"source"` // "macos-scutil-http" | "macos-scutil-https" | "macos-scutil-socks" | "env" | "none"
}

// DetectSystemProxy returns the best detected local proxy URL (or "" if none).
func DetectSystemProxy() string {
	return DetectSystemProxyInfo().ProxyURL
}

// DetectSystemProxyInfo detects the system proxy from macOS `scutil --proxy` first,
// falling back to standard proxy environment variables.
func DetectSystemProxyInfo() ProxyDetectResult {
	if runtime.GOOS == "darwin" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy").Output()
		if err != nil {
			out, err = exec.CommandContext(ctx, "scutil", "--proxy").Output()
		}
		if err == nil {
			if res := ParseScutilProxy(string(out)); res.ProxyURL != "" {
				return res
			}
		}
	}

	for _, envKey := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
			if !strings.Contains(v, "://") {
				v = "http://" + v
			}
			return ProxyDetectResult{
				ProxyURL: v,
				Source:   "env:" + envKey,
			}
		}
	}

	return ProxyDetectResult{Source: "none"}
}

// ParseScutilProxy parses macOS `scutil --proxy` dictionary output into a usable proxy URL.
// Priority: HTTPEnable -> HTTPSEnable -> SOCKSEnable.
func ParseScutilProxy(output string) ProxyDetectResult {
	kv := make(map[string]string)
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		idx := strings.Index(line, ":")
		if idx <= 0 {
			continue
		}
		k := strings.TrimSpace(line[:idx])
		v := strings.TrimSpace(line[idx+1:])
		if k != "" && v != "" {
			kv[k] = v
		}
	}

	if kv["HTTPEnable"] == "1" && kv["HTTPProxy"] != "" && kv["HTTPPort"] != "" {
		return ProxyDetectResult{
			ProxyURL: "http://" + net.JoinHostPort(kv["HTTPProxy"], kv["HTTPPort"]),
			Source:   "macos-scutil-http",
		}
	}
	if kv["HTTPSEnable"] == "1" && kv["HTTPSProxy"] != "" && kv["HTTPSPort"] != "" {
		return ProxyDetectResult{
			ProxyURL: "http://" + net.JoinHostPort(kv["HTTPSProxy"], kv["HTTPSPort"]),
			Source:   "macos-scutil-https",
		}
	}
	if kv["SOCKSEnable"] == "1" && kv["SOCKSProxy"] != "" && kv["SOCKSPort"] != "" {
		return ProxyDetectResult{
			ProxyURL: "socks5://" + net.JoinHostPort(kv["SOCKSProxy"], kv["SOCKSPort"]),
			Source:   "macos-scutil-socks",
		}
	}
	return ProxyDetectResult{Source: "none"}
}
