package system

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"
)

const (
	LaunchAgentLabel = "com.llmhub.daemon"
	DefaultAppBinary = "/Applications/LLM Hub.app/Contents/Resources/bin/llm-hubd"
)

// AutoStartStatus reports the current macOS LaunchAgent configuration.
type AutoStartStatus struct {
	Enabled    bool   `json:"enabled"`
	Label      string `json:"label"`
	PlistPath  string `json:"plist_path"`
	BinaryPath string `json:"binary_path"`
	LogPath    string `json:"log_path"`
}

// DefaultPlistPath returns ~/Library/LaunchAgents/com.llmhub.daemon.plist.
func DefaultPlistPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "LaunchAgents", LaunchAgentLabel+".plist")
}

// DefaultLogPath returns ~/Library/Logs/llm-hubd.log.
func DefaultLogPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "/tmp/llm-hubd.log"
	}
	return filepath.Join(home, "Library", "Logs", "llm-hubd.log")
}

// RenderLaunchAgentPlist produces a valid macOS LaunchAgent XML property list.
func RenderLaunchAgentPlist(binaryPath, logPath string) string {
	if strings.TrimSpace(binaryPath) == "" {
		binaryPath = DefaultAppBinary
	}
	if strings.TrimSpace(logPath) == "" {
		logPath = DefaultLogPath()
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>StandardOutPath</key>
	<string>%s</string>
	<key>StandardErrorPath</key>
	<string>%s</string>
</dict>
</plist>
`, html.EscapeString(LaunchAgentLabel), html.EscapeString(binaryPath), html.EscapeString(logPath), html.EscapeString(logPath))
}

// GetAutoStartStatus inspects whether plistPath currently exists.
func GetAutoStartStatus(plistPath, binaryPath, logPath string) AutoStartStatus {
	if plistPath == "" {
		plistPath = DefaultPlistPath()
	}
	if binaryPath == "" {
		binaryPath = DefaultAppBinary
	}
	if logPath == "" {
		logPath = DefaultLogPath()
	}
	_, err := os.Stat(plistPath)
	return AutoStartStatus{
		Enabled:    err == nil,
		Label:      LaunchAgentLabel,
		PlistPath:  plistPath,
		BinaryPath: binaryPath,
		LogPath:    logPath,
	}
}

// SetAutoStart creates or removes the LaunchAgent plist file atomically.
func SetAutoStart(plistPath, binaryPath, logPath string, enabled bool) (AutoStartStatus, error) {
	if plistPath == "" {
		plistPath = DefaultPlistPath()
	}
	if binaryPath == "" {
		binaryPath = DefaultAppBinary
	}
	if logPath == "" {
		logPath = DefaultLogPath()
	}
	if plistPath == "" {
		return AutoStartStatus{}, fmt.Errorf("unable to resolve LaunchAgents path")
	}

	if enabled {
		if err := os.MkdirAll(filepath.Dir(plistPath), 0o755); err != nil {
			return AutoStartStatus{}, fmt.Errorf("mkdir LaunchAgents: %w", err)
		}
		if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
			return AutoStartStatus{}, fmt.Errorf("mkdir Logs: %w", err)
		}
		content := RenderLaunchAgentPlist(binaryPath, logPath)
		tmp := plistPath + ".tmp"
		if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
			return AutoStartStatus{}, fmt.Errorf("write plist: %w", err)
		}
		if err := os.Rename(tmp, plistPath); err != nil {
			_ = os.Remove(tmp)
			return AutoStartStatus{}, fmt.Errorf("install plist: %w", err)
		}
	} else {
		if err := os.Remove(plistPath); err != nil && !os.IsNotExist(err) {
			return AutoStartStatus{}, fmt.Errorf("remove plist: %w", err)
		}
	}

	return GetAutoStartStatus(plistPath, binaryPath, logPath), nil
}
