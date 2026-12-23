package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, path string, age time.Duration) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-age)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

func tempHome(t *testing.T) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return home
}

func TestValidatorRejects(t *testing.T) {
	home, outside := tempHome(t), tempHome(t)
	write(t, filepath.Join(home, "Library/Caches/com.apple.x/f"), 0)
	write(t, filepath.Join(home, "Documents/f"), 0)
	write(t, filepath.Join(home, ".vscode/f"), 0)
	if err := os.Symlink(outside, filepath.Join(home, "Library/Caches/link")); err != nil {
		t.Fatal(err)
	}
	for _, r := range []Rule{
		{Kind: "cache", Path: outside, MinAgeDays: 9},
		{Kind: "cache", Path: "~/Library/Caches/../../Documents", MinAgeDays: 9},
		{Kind: "cache", Path: "~/Library/Caches/link", MinAgeDays: 9},
		{Kind: "cache", Path: "~/Library/Caches/com.apple.x", MinAgeDays: 9},
		{Kind: "cache", Path: "~/Library/Caches", MinAgeDays: 9},
		{Kind: "cache", Path: "~/Documents", MinAgeDays: 9},
		{Kind: "artifact", Name: "Documents", Path: "~", MinAgeDays: 30},
		{Kind: "artifact", Name: "node_modules", Path: "~/.vscode", MinAgeDays: 30},
		{Kind: "artifact", Name: "node_modules", Path: "~", MinAgeDays: 0},
		{Kind: "command", Command: "rm -rf /"},
	} {
		if r.validate(home) == nil {
			t.Errorf("accepted %+v", r)
		}
	}
}

func TestRunDeletesOnlyMatches(t *testing.T) {
	home := tempHome(t)
	old := 90 * 24 * time.Hour
	gone := []string{"Projects/idle/node_modules", "Library/Caches/pip/old"}
	kept := []string{
		"Projects/active/node_modules",
		"Projects/nomarker/node_modules",
		"Library/Caches/pip/new",
	}
	for _, dir := range append(gone, kept...) {
		write(t, filepath.Join(home, dir, "f"), old)
	}
	write(t, filepath.Join(home, "Library/Caches/pip/new/f"), 0)
	write(t, filepath.Join(home, "Projects/idle/package.json"), old)
	write(t, filepath.Join(home, "Projects/active/package.json"), old)
	write(t, filepath.Join(home, "Projects/active/src/index.js"), 0)

	for _, r := range []Rule{
		{Kind: "artifact", Name: "node_modules", Path: "~/Projects", MinAgeDays: 30},
		{Kind: "cache", Path: "~/Library/Caches/pip", MinAgeDays: 30},
	} {
		if result := apply(home, r); result.Error != "" {
			t.Fatal(result.Error)
		}
	}
	for _, dir := range gone {
		if _, err := os.Stat(filepath.Join(home, dir)); err == nil {
			t.Errorf("%s was not deleted", dir)
		}
	}
	for _, dir := range kept {
		if _, err := os.Stat(filepath.Join(home, dir)); err != nil {
			t.Errorf("%s was deleted", dir)
		}
	}
}

func TestNewer(t *testing.T) {
	if !newer("v0.10.0", "0.9.1") || newer("v0.1.0", "0.1.0") || newer("v0.1.0", "0.2.0") || newer("junk", "0.1.0") {
		t.Fatal("wrong version order")
	}
}
