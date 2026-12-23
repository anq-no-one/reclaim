package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

const label = "com.andrii.reclaim.daily"

const plist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key><array><string>%s</string><string>run</string>%s</array>
  <key>EnvironmentVariables</key><dict><key>PATH</key><string>%s</string></dict>
  <key>StartCalendarInterval</key><dict><key>Hour</key><integer>12</integer><key>Minute</key><integer>0</integer></dict>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%[5]s</string>
</dict></plist>
`

func escape(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

func plistPath(home string) string {
	return filepath.Join(home, "Library", "LaunchAgents", label+".plist")
}

func scheduled(home string) (on, updates bool) {
	data, err := os.ReadFile(plistPath(home))
	return err == nil, bytes.Contains(data, []byte("<string>--update</string>"))
}

func scheduleOn(home string, updates bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	var flag string
	if updates {
		flag = "<string>--update</string>"
	}
	path := plistPath(home)
	log := filepath.Join(stateDir(home), "daily.log")
	content := fmt.Sprintf(plist, label, escape(exe), flag, escape(os.Getenv("PATH")), escape(log))
	if err := errors.Join(
		os.MkdirAll(stateDir(home), 0o700),
		os.MkdirAll(filepath.Dir(path), 0o755),
		os.WriteFile(path, []byte(content), 0o600),
	); err != nil {
		return err
	}
	domain := fmt.Sprintf("gui/%d", os.Getuid())
	exec.Command("launchctl", "bootout", domain+"/"+label).Run()
	if out, err := exec.Command("launchctl", "bootstrap", domain, path).CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl: %w: %s", err, out)
	}
	return nil
}

func scheduleOff(home string) error {
	if out, err := exec.Command("launchctl", "bootout", fmt.Sprintf("gui/%d/%s", os.Getuid(), label)).CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl: %w: %s", err, out)
	}
	return os.Remove(plistPath(home))
}
