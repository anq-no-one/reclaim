package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

var markers = map[string][]string{
	"node_modules": {"package.json"},
	"target":       {"Cargo.toml", "pom.xml"},
	".build":       {"Package.swift"},
}

var unscanned = []string{
	".Trash",
	"Library/CloudStorage",
	"Library/Containers",
	"Library/Group Containers",
	"Library/Mobile Documents",
}

type Entry struct {
	Path     string `json:"path"`
	Size     int64  `json:"bytes"`
	IdleDays int    `json:"idle_days"`
	Kind     string `json:"kind,omitempty"`
}

type walker struct {
	home      string
	dev       int32
	seen      map[uint64]bool
	artifacts []Entry
	dirs      []Entry
	skipped   int
}

func newWalker(home string) *walker {
	w := &walker{home: home, seen: map[uint64]bool{}}
	if info, err := os.Lstat(home); err == nil {
		w.dev = info.Sys().(*syscall.Stat_t).Dev
	}
	return w
}

func idleDays(newest time.Time) int {
	if newest.IsZero() {
		return 0
	}
	return int(time.Since(newest).Hours() / 24)
}

func (w *walker) walk(path string, depth int, projects bool) (size int64, newest time.Time) {
	info, err := os.Lstat(path)
	if err != nil {
		w.skipped++
		return 0, newest
	}
	st := info.Sys().(*syscall.Stat_t)
	if st.Dev != w.dev {
		return 0, newest
	}
	if st.Nlink > 1 && !info.IsDir() {
		if w.seen[st.Ino] {
			return 0, info.ModTime()
		}
		w.seen[st.Ino] = true
	}
	size = st.Blocks * 512
	if !info.IsDir() {
		return size, info.ModTime()
	}
	if rel, err := filepath.Rel(w.home, path); err == nil && slices.Contains(unscanned, rel) {
		return 0, newest
	}
	children, err := os.ReadDir(path)
	if err != nil {
		w.skipped++
		return size, newest
	}
	var found []int
	for _, child := range children {
		name := child.Name()
		childPath := filepath.Join(path, name)
		if projects && child.IsDir() && isArtifact(path, name) {
			childSize, _ := w.walk(childPath, depth+1, false)
			size += childSize
			found = append(found, len(w.artifacts))
			w.artifacts = append(w.artifacts, Entry{Path: childPath, Size: childSize, Kind: name})
			continue
		}
		childSize, childNewest := w.walk(childPath, depth+1, projects && searchable(child))
		size += childSize
		if childNewest.After(newest) {
			newest = childNewest
		}
	}
	for _, i := range found {
		w.artifacts[i].IdleDays = idleDays(newest)
	}
	if depth > 0 && depth <= 4 {
		w.dirs = append(w.dirs, Entry{Path: path, Size: size, IdleDays: idleDays(newest)})
	}
	return size, newest
}

func searchable(d fs.DirEntry) bool {
	name := d.Name()
	return !strings.HasPrefix(name, ".") && name != "Library" && name != "Applications"
}

func isArtifact(project, name string) bool {
	for _, marker := range markers[name] {
		if _, err := os.Lstat(filepath.Join(project, marker)); err == nil {
			return true
		}
	}
	return false
}

func largest(entries []Entry, limit int, minSize int64) []Entry {
	sorted := slices.Clone(entries)
	slices.SortFunc(sorted, func(a, b Entry) int { return int(min(max(b.Size-a.Size, -1), 1)) })
	for i, e := range sorted {
		if i == limit || e.Size < minSize {
			return sorted[:i]
		}
	}
	return sorted
}

type Report struct {
	FreeBytes int64   `json:"free_bytes"`
	Total     int64   `json:"home_bytes"`
	Dirs      []Entry `json:"largest_dirs"`
	Artifacts []Entry `json:"build_artifacts"`
	Caches    []Entry `json:"caches"`
	Skipped   int     `json:"unreadable"`
}

func scan(home string) Report {
	w := newWalker(home)
	total, _ := w.walk(home, 0, true)
	var caches []Entry
	for _, d := range w.dirs {
		if checkCache(home, d.Path) == nil {
			caches = append(caches, d)
		}
	}
	const minSize = 100 << 20
	return Report{
		FreeBytes: freeBytes(home),
		Total:     total,
		Dirs:      largest(w.dirs, 60, minSize),
		Artifacts: largest(w.artifacts, 40, minSize),
		Caches:    largest(caches, 40, minSize),
		Skipped:   w.skipped,
	}
}

func freeBytes(path string) int64 {
	var s syscall.Statfs_t
	if syscall.Statfs(path, &s) != nil {
		return 0
	}
	return int64(s.Bavail) * int64(s.Bsize)
}
