package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type Rule struct {
	Kind       string `json:"kind"`
	Path       string `json:"path,omitempty"`
	Name       string `json:"name,omitempty"`
	Command    string `json:"command,omitempty"`
	MinAgeDays int    `json:"min_age_days,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

var commands = map[string][]string{
	"brew-cleanup":       {"brew", "cleanup"},
	"simctl-unavailable": {"xcrun", "simctl", "delete", "unavailable"},
	"docker-builder":     {"docker", "builder", "prune", "-f"},
	"go-build-cache":     {"go", "clean", "-cache"},
	"npm-cache":          {"npm", "cache", "clean", "--force"},
	"pnpm-store":         {"pnpm", "store", "prune"},
}

var cacheParents = []string{"Library/Caches", ".cache"}

var cacheDirs = []string{
	".bun/install/cache",
	".cargo/registry/cache",
	".gradle/caches",
	".npm/_cacache",
	"Library/Developer/CoreSimulator/Caches",
	"Library/Developer/Xcode/DerivedData",
	"Library/Developer/Xcode/iOS DeviceSupport",
}

var deniedCaches = []string{
	".cache/huggingface/stored_tokens",
	".cache/huggingface/token",
	"library/caches/cloudkit",
	"library/caches/com.apple.",
}

func (r Rule) key() string {
	return r.Kind + " " + r.Name + r.Command + " " + r.Path
}

func expand(home, path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		return filepath.Join(home, path[1:])
	}
	return filepath.Clean(path)
}

func insideHome(home, path string) (string, error) {
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(home, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errors.New("outside the home directory")
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if real != filepath.Join(realHome, rel) {
		return "", errors.New("goes through a symlink")
	}
	return rel, nil
}

func checkCache(home, path string) error {
	rel, err := insideHome(home, path)
	if err != nil {
		return err
	}
	lower := strings.ToLower(rel)
	for _, denied := range deniedCaches {
		if strings.HasPrefix(lower, denied) {
			return errors.New("protected cache")
		}
	}
	for _, dir := range cacheDirs {
		if rel == dir || strings.HasPrefix(rel, dir+"/") {
			return nil
		}
	}
	for _, parent := range cacheParents {
		if strings.HasPrefix(rel, parent+"/") {
			return nil
		}
	}
	return errors.New("not a known cache directory")
}

func (r Rule) validate(home string) error {
	switch r.Kind {
	case "command":
		if commands[r.Command] == nil || r.Path != "" || r.Name != "" {
			return errors.New("unknown command")
		}
		return nil
	case "cache":
		if r.MinAgeDays < 1 {
			return errors.New("cache rules need min_age_days of at least 1")
		}
		return checkCache(home, expand(home, r.Path))
	case "artifact":
		if markers[r.Name] == nil {
			return errors.New("unknown artifact name")
		}
		if r.MinAgeDays < 7 {
			return errors.New("artifact rules need min_age_days of at least 7")
		}
		rel, err := insideHome(home, expand(home, r.Path))
		if err != nil {
			return err
		}
		for _, part := range strings.Split(rel, "/") {
			if part != "." && (strings.HasPrefix(part, ".") || part == "Library" || part == "Applications") {
				return errors.New("projects are not searched there")
			}
		}
		return nil
	}
	return fmt.Errorf("unknown kind %q", r.Kind)
}

func stateDir(home string) string {
	return filepath.Join(home, "Library", "Application Support", "reclaim")
}

func loadRules(home string) ([]Rule, error) {
	data, err := os.ReadFile(filepath.Join(stateDir(home), "rules.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rules []Rule
	return rules, json.Unmarshal(data, &rules)
}

func saveRule(home string, rule Rule) error {
	return editRules(home, rule.key(), &rule)
}

func removeRule(home, key string) error {
	return editRules(home, key, nil)
}

func editRules(home, key string, add *Rule) error {
	rules, err := loadRules(home)
	if err != nil {
		return err
	}
	rules = slices.DeleteFunc(rules, func(r Rule) bool { return r.key() == key })
	if add != nil {
		rules = append(rules, *add)
	}
	data, err := json.MarshalIndent(rules, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(stateDir(home), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(stateDir(home), "rules.json"), data, 0o600)
}
