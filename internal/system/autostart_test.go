package system

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLaunchAgentPlistGenerationAndToggle(t *testing.T) {
	tmp := t.TempDir()
	plistPath := filepath.Join(tmp, "LaunchAgents", LaunchAgentLabel+".plist")
	logPath := filepath.Join(tmp, "Logs", "llm-hubd.log")
	binPath := "/Applications/LLM Hub.app/Contents/Resources/bin/llm-hubd"

	st0 := GetAutoStartStatus(plistPath, binPath, logPath)
	if st0.Enabled {
		t.Fatalf("expected autostart disabled initially")
	}

	st1, err := SetAutoStart(plistPath, binPath, logPath, true)
	if err != nil {
		t.Fatalf("SetAutoStart(true): %v", err)
	}
	if !st1.Enabled {
		t.Fatalf("expected autostart enabled after toggle on")
	}
	data, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatalf("read generated plist: %v", err)
	}
	xml := string(data)
	for _, want := range []string{
		"<string>" + LaunchAgentLabel + "</string>",
		"<string>" + binPath + "</string>",
		"<key>RunAtLoad</key>",
		"<key>KeepAlive</key>",
		"<true/>",
		"<string>" + logPath + "</string>",
	} {
		if !strings.Contains(xml, want) {
			t.Fatalf("plist missing %q:\n%s", want, xml)
		}
	}

	st2, err := SetAutoStart(plistPath, binPath, logPath, false)
	if err != nil {
		t.Fatalf("SetAutoStart(false): %v", err)
	}
	if st2.Enabled {
		t.Fatalf("expected autostart disabled after toggle off")
	}
	if _, err := os.Stat(plistPath); !os.IsNotExist(err) {
		t.Fatalf("expected plist file removed")
	}
}
