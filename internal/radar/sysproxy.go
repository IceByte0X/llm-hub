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

// DetectSystemProxyInfo detects the system proxy from macOS `scutil --proxy` or
// Windows Registry (`Internet Settings`), falling back to standard proxy environment variables.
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
	} else if runtime.GOOS == "windows" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "reg", "query", `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`).Output()
		if err == nil {
			if res := ParseWindowsRegProxy(string(out)); res.ProxyURL != "" {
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

// ParseWindowsRegProxy parses `reg query HKCU\...\Internet Settings` output into a usable proxy URL.
func ParseWindowsRegProxy(output string) ProxyDetectResult {
	var enabled bool
	var server string
	for _, rawLine := range strings.Split(output, "\n") {
		fields := strings.Fields(rawLine)
		if len(fields) < 3 {
			continue
		}
		key := strings.ToLower(fields[0])
		val := strings.TrimSpace(strings.Join(fields[2:], " "))
		switch key {
		case "proxyenable":
			if val == "0x1" || val == "1" {
				enabled = true
			}
		case "proxyserver":
			server = val
		}
	}
	if !enabled || server == "" {
		return ProxyDetectResult{Source: "none"}
	}
	// Handle per-scheme format like "http=127.0.0.1:7890;https=127.0.0.1:7890"
	if strings.Contains(server, "=") {
		picked := ""
		for _, part := range strings.Split(server, ";") {
			part = strings.TrimSpace(part)
			if k, v, ok := strings.Cut(part, "="); ok {
				k = strings.ToLower(strings.TrimSpace(k))
				v = strings.TrimSpace(v)
				if k == "https" || (k == "http" && picked == "") {
					picked = v
				} else if k == "socks" && picked == "" {
					picked = "socks5://" + v
				}
			}
		}
		server = picked
	}
	if server == "" {
		return ProxyDetectResult{Source: "none"}
	}
	if !strings.Contains(server, "://") {
		server = "http://" + server
	}
	return ProxyDetectResult{
		ProxyURL: server,
		Source:   "windows-registry",
	}
}
