// Package update replaces the running fleetdeck with the latest release.
//
// It reads the latest release from GitHub, downloads the binary for this
// platform and checksums.txt, checks the binary's SHA-256, and swaps it in.
// While the repo is private, it falls back to the GitHub CLI (gh), which
// carries your sign-in.
package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Repo is where releases come from.
const Repo = "0aub/fleetdeck"

// API is the GitHub API base; tests point it at a local server.
var API = "https://api.github.com"

// Asset is the release file name for this platform.
func Asset(goos, goarch string) string {
	name := "fleetdeck-" + goos + "-" + goarch
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

type release struct {
	Tag    string `json:"tag_name"`
	Assets []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

var client = &http.Client{Timeout: 2 * time.Minute}

// Latest returns the newest release's tag.
func Latest() (string, error) {
	r, err := latest()
	if err != nil {
		return "", err
	}
	return r.Tag, nil
}

func latest() (release, error) {
	var r release
	resp, err := client.Get(API + "/repos/" + Repo + "/releases/latest")
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			err = json.NewDecoder(resp.Body).Decode(&r)
			return r, err
		}
		err = fmt.Errorf("GitHub answered %s", resp.Status)
	}
	// private repo, rate limit or no network: try the signed-in GitHub CLI
	if gh, lerr := exec.LookPath("gh"); lerr == nil {
		out, gerr := exec.Command(gh, "api", "repos/"+Repo+"/releases/latest").Output()
		if gerr == nil {
			return r, json.Unmarshal(out, &r)
		}
	}
	return r, fmt.Errorf("can't read the latest release: %v", err)
}

// Newer reports whether tag is a newer version than current. A "dev" build
// is always older.
func Newer(tag, current string) bool {
	a, okA := parse(tag)
	b, okB := parse(current)
	if !okA {
		return false
	}
	if !okB {
		return true
	}
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func parse(v string) ([3]int, bool) {
	var n [3]int
	v = strings.TrimPrefix(v, "v")
	v, _, _ = strings.Cut(v, "-")
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return n, false
	}
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil {
			return n, false
		}
		n[i] = x
	}
	return n, true
}

// To downloads the latest release and replaces the program at exe with it.
// It returns the installed tag.
func To(exe, current string) (string, error) {
	r, err := latest()
	if err != nil {
		return "", err
	}
	if !Newer(r.Tag, current) {
		return r.Tag, ErrUpToDate
	}
	asset := Asset(runtime.GOOS, runtime.GOARCH)
	dir := filepath.Dir(exe)
	tmp, err := os.MkdirTemp(dir, ".fleetdeck-update-")
	if err != nil {
		return "", fmt.Errorf("can't write next to %s: %v", exe, err)
	}
	defer os.RemoveAll(tmp)
	if err := download(r, asset, tmp); err != nil {
		return "", err
	}
	if err := verify(filepath.Join(tmp, asset), filepath.Join(tmp, "checksums.txt"), asset); err != nil {
		return "", err
	}
	if err := os.Chmod(filepath.Join(tmp, asset), 0o755); err != nil {
		return "", err
	}
	return r.Tag, swap(filepath.Join(tmp, asset), exe)
}

// ErrUpToDate means there is nothing newer.
var ErrUpToDate = errors.New("already up to date")

func download(r release, asset, dir string) error {
	urls := map[string]string{}
	for _, a := range r.Assets {
		urls[a.Name] = a.URL
	}
	if urls[asset] != "" && urls["checksums.txt"] != "" {
		ok := true
		for _, name := range []string{asset, "checksums.txt"} {
			if err := fetch(urls[name], filepath.Join(dir, name)); err != nil {
				ok = false
				break
			}
		}
		if ok {
			return nil
		}
	}
	gh, err := exec.LookPath("gh")
	if err != nil {
		return fmt.Errorf("release %s has no %s to download", r.Tag, asset)
	}
	out, err := exec.Command(gh, "release", "download", r.Tag, "--repo", Repo,
		"--pattern", asset, "--pattern", "checksums.txt", "--dir", dir, "--clobber").CombinedOutput()
	if err != nil {
		return fmt.Errorf("gh release download: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func fetch(url, path string) error {
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, resp.Status)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// verify checks file against its line in checksums.txt.
func verify(file, sums, asset string) error {
	b, err := os.ReadFile(sums)
	if err != nil {
		return err
	}
	want := ""
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == asset {
			want = strings.ToLower(f[0])
		}
	}
	if want == "" {
		return fmt.Errorf("%s is not in checksums.txt", asset)
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return errors.New("checksum mismatch: the download is damaged or was changed; nothing was replaced")
	}
	return nil
}

// swap puts next in place of exe. A running program can't be overwritten
// on Windows but can be renamed, so the old one moves aside first.
func swap(next, exe string) error {
	old := exe + ".old"
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return err
	}
	if err := os.Rename(next, exe); err != nil {
		os.Rename(old, exe)
		return err
	}
	if runtime.GOOS != "windows" {
		os.Remove(old)
	}
	return nil
}

// FromFile installs the program at src in place of exe, after checking that
// it runs and says it is fleetdeck. It returns the version src reports.
// Use it to install a build you were sent by hand.
func FromFile(src, exe string) (string, error) {
	st, err := os.Stat(src)
	switch {
	case os.IsNotExist(err):
		return "", fmt.Errorf("there is no file at %s on this machine", src)
	case err != nil:
		return "", err
	case st.IsDir():
		return "", fmt.Errorf("%s is a folder, not the fleetdeck file", src)
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	// copy first and check the copy, so a file without run permission (from
	// a browser download or a Windows folder) still works
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".fleetdeck-new-")
	if err != nil {
		return "", fmt.Errorf("can't write next to %s: %v", exe, err)
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return "", err
	}
	out, err := exec.Command(tmp.Name(), "version").Output()
	version := strings.TrimSpace(string(out))
	if err != nil || !strings.HasPrefix(version, "fleetdeck ") {
		return "", fmt.Errorf("%s isn't a fleetdeck that runs here (%d bytes; the file for this machine is fleetdeck-%s-%s)", src, st.Size(), runtime.GOOS, runtime.GOARCH)
	}
	return strings.TrimPrefix(version, "fleetdeck "), swap(tmp.Name(), exe)
}
