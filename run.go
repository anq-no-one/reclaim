package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Result struct {
	Rule    string   `json:"rule"`
	Freed   int64    `json:"freed_bytes"`
	Deleted []string `json:"deleted,omitempty"`
	Error   string   `json:"error,omitempty"`
}

type Run struct {
	Time      time.Time `json:"time"`
	FreeBytes int64     `json:"free_bytes"`
	Results   []Result  `json:"results"`
}

func matches(home string, r Rule) ([]Entry, error) {
	if err := r.validate(home); err != nil {
		return nil, err
	}
	root := expand(home, r.Path)
	w := newWalker(home)
	var found []Entry
	switch r.Kind {
	case "cache":
		children, err := os.ReadDir(root)
		if err != nil {
			return nil, err
		}
		for _, child := range children {
			path := filepath.Join(root, child.Name())
			if child.Type()&os.ModeSymlink != 0 || checkCache(home, path) != nil {
				continue
			}
			size, newest := w.walk(path, 0, false)
			if idle := idleDays(newest); !newest.IsZero() && idle >= r.MinAgeDays {
				found = append(found, Entry{Path: path, Size: size, IdleDays: idle})
			}
		}
	case "artifact":
		w.walk(root, 0, true)
		for _, a := range w.artifacts {
			if a.Kind == r.Name && a.IdleDays >= r.MinAgeDays && !tracked(a.Path) {
				found = append(found, a)
			}
		}
	}
	return found, nil
}

func tracked(path string) bool {
	out, err := exec.Command("git", "-C", filepath.Dir(path), "ls-files", "--", filepath.Base(path)).Output()
	return err == nil && len(out) > 0
}

func apply(home string, r Rule) Result {
	result := Result{Rule: r.key()}
	if r.Kind == "command" {
		if err := r.validate(home); err != nil {
			result.Error = err.Error()
			return result
		}
		args := commands[r.Command]
		before := freeBytes(home)
		if out, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
			result.Error = strings.TrimSpace(err.Error() + " " + string(out))
		}
		result.Freed = max(freeBytes(home)-before, 0)
		return result
	}
	found, err := matches(home, r)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	var failures []error
	for _, e := range found {
		if _, err := insideHome(home, e.Path); err != nil {
			failures = append(failures, err)
		} else if err := os.RemoveAll(e.Path); err != nil {
			failures = append(failures, err)
		} else {
			result.Freed += e.Size
			result.Deleted = append(result.Deleted, e.Path)
		}
	}
	if err := errors.Join(failures...); err != nil {
		result.Error = err.Error()
	}
	return result
}

func describe(home string, r Rule) (string, error) {
	if r.Kind == "command" {
		if err := r.validate(home); err != nil {
			return "", err
		}
		return "  runs: " + strings.Join(commands[r.Command], " ") + "\n", nil
	}
	found, err := matches(home, r)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	var total int64
	for _, e := range found {
		total += e.Size
		fmt.Fprintf(&b, "  %8s  %3dd idle  %s\n", human(e.Size), e.IdleDays, printable(e.Path))
	}
	fmt.Fprintf(&b, "  would delete %d items, %s\n", len(found), human(total))
	return b.String(), nil
}

func runRules(out io.Writer, home string, dryRun bool) error {
	rules, err := loadRules(home)
	if err != nil {
		return err
	}
	if len(rules) == 0 {
		fmt.Fprintln(out, "No rules yet. Get some with: reclaim suggest")
		return nil
	}
	run := Run{Time: time.Now()}
	for _, r := range rules {
		fmt.Fprintln(out, printable(r.key()))
		if dryRun {
			preview, err := describe(home, r)
			if err != nil {
				fmt.Fprintln(out, "  skipped:", err)
			}
			fmt.Fprint(out, preview)
			continue
		}
		result := apply(home, r)
		fmt.Fprintf(out, "  freed %s\n", human(result.Freed))
		if result.Error != "" {
			fmt.Fprintln(out, "  error:", printable(result.Error))
		}
		run.Results = append(run.Results, result)
	}
	if dryRun {
		return nil
	}
	run.FreeBytes = freeBytes(home)
	return appendRun(home, run)
}

func historyPath(home string) string {
	return filepath.Join(stateDir(home), "history.jsonl")
}

func appendRun(home string, run Run) error {
	if err := os.MkdirAll(stateDir(home), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(historyPath(home), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	return errors.Join(json.NewEncoder(f).Encode(run), f.Close())
}

func loadRuns(home string) ([]Run, error) {
	f, err := os.Open(historyPath(home))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var runs []Run
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 64<<20)
	for lines.Scan() {
		var run Run
		if err := json.Unmarshal(lines.Bytes(), &run); err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, lines.Err()
}

type Stat struct {
	Rule   string `json:"rule"`
	Runs   int    `json:"runs"`
	Freed  int64  `json:"freed_bytes"`
	PerDay int64  `json:"regrowth_bytes_per_day"`
}

func stats(runs []Run) []Stat {
	var out []Stat
	index := map[string]int{}
	first := map[string]time.Time{}
	regrown := map[string]int64{}
	for _, run := range runs {
		for _, result := range run.Results {
			i, ok := index[result.Rule]
			if !ok {
				i = len(out)
				index[result.Rule] = i
				first[result.Rule] = run.Time
				out = append(out, Stat{Rule: result.Rule})
			} else {
				regrown[result.Rule] += result.Freed
			}
			out[i].Runs++
			out[i].Freed += result.Freed
			if days := run.Time.Sub(first[result.Rule]).Hours() / 24; days >= 1 {
				out[i].PerDay = int64(float64(regrown[result.Rule]) / days)
			}
		}
	}
	return out
}

func printHistory(out io.Writer, home string) error {
	runs, err := loadRuns(home)
	if err != nil {
		return err
	}
	for _, run := range runs[max(len(runs)-14, 0):] {
		var freed int64
		for _, r := range run.Results {
			freed += r.Freed
		}
		fmt.Fprintf(out, "%s  freed %8s  free %8s\n", run.Time.Format("2006-01-02 15:04"), human(freed), human(run.FreeBytes))
	}
	fmt.Fprintln(out)
	for _, s := range stats(runs) {
		fmt.Fprintf(out, "%8s total  %8s/day regrowth  %d runs  %s\n", human(s.Freed), human(s.PerDay), s.Runs, printable(s.Rule))
	}
	return nil
}
