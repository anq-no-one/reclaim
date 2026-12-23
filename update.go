package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	releases    = "https://github.com/anq-no-one/reclaim/releases"
	latestAPI   = "https://api.github.com/repos/anq-no-one/reclaim/releases/latest"
	requirement = `identifier "com.andrii.reclaim" and anchor apple generic and certificate leaf[subject.OU] = "R3XFQ7K885" and certificate leaf[field.1.2.840.113635.100.6.1.13]`
)

var client = &http.Client{Timeout: 5 * time.Minute}

func parseVersion(v string) (parts [3]int, ok bool) {
	fields := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(fields) != 3 {
		return parts, false
	}
	for i, field := range fields {
		n, err := strconv.Atoi(field)
		if err != nil {
			return parts, false
		}
		parts[i] = n
	}
	return parts, true
}

func newer(candidate, current string) bool {
	a, okA := parseVersion(candidate)
	b, okB := parseVersion(current)
	for i := range a {
		if okA && okB && a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func get(url string) (io.ReadCloser, error) {
	response, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("%s: %s", url, response.Status)
	}
	return response.Body, nil
}

func download(url, path string, mode os.FileMode, body io.ReadCloser) error {
	if body == nil {
		var err error
		if body, err = get(url); err != nil {
			return err
		}
	}
	defer body.Close()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, body)
	return errors.Join(err, f.Close())
}

func verify(path string) error {
	if out, err := exec.Command("codesign", "--verify", "--strict", "-R="+requirement, path).CombinedOutput(); err != nil {
		return fmt.Errorf("signature check failed: %w: %s", err, out)
	}
	return nil
}

func update(out io.Writer) error {
	if _, ok := parseVersion(version); !ok {
		fmt.Fprintln(out, "This is a development build; it does not update itself.")
		return nil
	}
	body, err := get(latestAPI)
	if err != nil {
		return err
	}
	defer body.Close()
	var release struct {
		Tag string `json:"tag_name"`
	}
	if err := json.NewDecoder(body).Decode(&release); err != nil {
		return err
	}
	if !newer(release.Tag, version) {
		fmt.Fprintf(out, "reclaim %s is up to date.\n", version)
		return nil
	}
	if err := install(releases + "/download/" + release.Tag + "/reclaim.dmg"); err != nil {
		return err
	}
	fmt.Fprintf(out, "Updated to %s.\n", release.Tag)
	return nil
}

func install(url string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "reclaim-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	image, mount := filepath.Join(work, "reclaim.dmg"), filepath.Join(work, "mount")
	if err := download(url, image, 0o600, nil); err != nil {
		return err
	}
	if out, err := exec.Command("hdiutil", "attach", "-nobrowse", "-readonly", "-mountpoint", mount, image).CombinedOutput(); err != nil {
		return fmt.Errorf("hdiutil: %w: %s", err, out)
	}
	defer exec.Command("hdiutil", "detach", "-quiet", mount).Run()
	source, err := os.Open(filepath.Join(mount, "reclaim"))
	if err != nil {
		return err
	}
	next := exe + ".new"
	os.Remove(next)
	defer os.Remove(next)
	if err := download("", next, 0o755, source); err != nil {
		return err
	}
	if err := verify(next); err != nil {
		return err
	}
	return os.Rename(next, exe)
}
