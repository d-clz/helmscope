package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Remote charts in Charts mode. "helm pull" puts the packaged chart in
// <cache>/pull/<id>/ next to a small remote.json saying where it came from.
// The UI addresses it as "remote:<id>", never by file path.

const (
	remotePrefix = "remote:"
	remoteMeta   = "remote.json"
)

var (
	reRepoChart = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$`)
	reURLPath   = regexp.MustCompile(`^/[A-Za-z0-9._~%+/-]+$`)
	reVersionQ  = regexp.MustCompile(`^[A-Za-z0-9.+~^<>=!*|, -]*$`)
	reRemoteID  = regexp.MustCompile(`^[0-9a-f]{16}$`)
)

type remoteRef struct {
	Ref     string `json:"ref"`
	Version string `json:"version"` // as asked for: exact, a range, or "" for latest
}

// check accepts what "helm pull" takes: oci://host/path/chart, repo/chart
// from "helm repo add", or a direct http(s) link to a .tgz.
func (r remoteRef) check() error {
	if len(r.Version) > 100 || !reVersionQ.MatchString(r.Version) {
		return fmt.Errorf("version %q is not a version or range", r.Version)
	}
	if !strings.Contains(r.Ref, "://") {
		if !reRepoChart.MatchString(r.Ref) {
			return errors.New("use oci://host/path/chart, repo/chart, or an https link to a .tgz")
		}
		return nil
	}
	u, err := url.Parse(r.Ref)
	if err != nil {
		return errors.New("chart URL does not parse")
	}
	if u.User != nil {
		return errors.New("don't put credentials in the URL; run helm registry login or helm repo add instead")
	}
	if u.Host == "" || !reURLPath.MatchString(u.Path) || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("chart URL needs a host and a plain path")
	}
	switch u.Scheme {
	case "oci":
		if strings.Contains(u.Path, ":") {
			return errors.New("put the version in the version field, not in the URL")
		}
	case "http", "https":
		if !strings.HasSuffix(u.Path, ".tgz") {
			return errors.New("an http(s) link must point at a .tgz; for a chart repo use helm repo add, then repo/chart")
		}
		if r.Version != "" {
			return errors.New("a direct .tgz link already fixes the version; leave the version empty")
		}
	default:
		return fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	return nil
}

// cacheID names a cache entry. Everything that can change which chart comes
// back has to be part of it.
func cacheID(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:8])
}

// cached returns the chart in the cache dir out, running fetch when there is
// none or refresh is set. fetch writes to a scratch dir that replaces out only
// if it produced a chart, so a failed refresh keeps the old copy. The result
// is nil when the cache was used as is; the path is "" when there is no chart.
func (s *server) cached(out string, refresh bool, fetch func(dir string) runResult) (string, *runResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := findChart(out)
	if old != "" && !refresh {
		return old, nil, nil
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", nil, err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(out), "tmp-")
	if err != nil {
		return "", nil, err
	}
	defer os.RemoveAll(tmp)
	res := fetch(tmp)
	if !res.OK || findChart(tmp) == "" {
		return old, &res, nil
	}
	if err := os.RemoveAll(out); err != nil {
		return "", &res, err
	}
	if err := os.Rename(tmp, out); err != nil {
		return "", &res, err
	}
	return findChart(out), &res, nil
}

func (s *server) pullDir(id string) string { return filepath.Join(s.cfg.CacheDir, "pull", id) }

// resolveChart maps a chart path from the UI to a file or folder: "remote:<id>"
// to the pull cache, anything else to the scan root. ref is nil for local ones.
func (s *server) resolveChart(p string) (abs string, ref *remoteRef, err error) {
	id, ok := strings.CutPrefix(p, remotePrefix)
	if !ok {
		abs, err = s.resolve(p)
		return abs, nil, err
	}
	if !reRemoteID.MatchString(id) {
		return "", nil, errors.New("bad remote chart id")
	}
	ref, err = readRemoteMeta(s.pullDir(id))
	if err == nil {
		abs = findChart(s.pullDir(id))
	}
	if abs == "" {
		return "", nil, errors.New("this remote chart is no longer in the cache; pull it again")
	}
	return abs, ref, nil
}

func readRemoteMeta(dir string) (*remoteRef, error) {
	b, err := os.ReadFile(filepath.Join(dir, remoteMeta))
	if err != nil {
		return nil, err
	}
	var r remoteRef
	return &r, json.Unmarshal(b, &r)
}

// remoteCharts lists what has been pulled so far.
func (s *server) remoteCharts() []chartRef {
	var out []chartRef
	ents, _ := os.ReadDir(filepath.Join(s.cfg.CacheDir, "pull"))
	for _, e := range ents {
		if !reRemoteID.MatchString(e.Name()) {
			continue
		}
		ref, err := readRemoteMeta(s.pullDir(e.Name()))
		if err != nil {
			continue
		}
		if m, ok := tgzMeta(findChart(s.pullDir(e.Name()))); ok {
			out = append(out, chartRef{Name: m.name, Version: m.version, Description: m.description,
				Path: remotePrefix + e.Name(), Kind: "remote", Remote: ref})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Remote.Ref != b.Remote.Ref {
			return a.Remote.Ref < b.Remote.Ref
		}
		if a.Version != b.Version {
			return a.Version < b.Version
		}
		return a.Path < b.Path
	})
	return out
}

// ---- handlers --------------------------------------------------------------

type pullReq struct {
	remoteRef
	Refresh bool `json:"refresh"`
}

// handlePull answers with the chart's "remote:<id>" path, or an empty path when
// there is no chart. pull is null when the cache was used; a failed pull next
// to a path means the refresh failed and the older copy is still in place.
func (s *server) handlePull(w http.ResponseWriter, r *http.Request) {
	var req pullReq
	if err := readBody(r, &req); err != nil {
		fail(w, 400, "bad request: %v", err)
		return
	}
	ref := remoteRef{Ref: strings.TrimSpace(req.Ref), Version: strings.TrimSpace(req.Version)}
	if err := ref.check(); err != nil {
		fail(w, 400, "%v", err)
		return
	}
	id := cacheID(ref.Ref, ref.Version)
	var metaErr error
	p, res, err := s.cached(s.pullDir(id), req.Refresh, func(dir string) runResult {
		args := []string{"pull", ref.Ref}
		if ref.Version != "" {
			args = append(args, "--version="+ref.Version)
		}
		args = append(args, "--destination", dir)
		args = append(args, strings.Fields(s.cfg.PullArgs)...)
		rr := s.run(r.Context(), s.cfg.Root, s.cfg.Helm, args...)
		b, _ := json.Marshal(ref)
		metaErr = os.WriteFile(filepath.Join(dir, remoteMeta), b, 0o644)
		return rr
	})
	if err = errors.Join(err, metaErr); err != nil {
		fail(w, 500, "cache: %v", err)
		return
	}
	out := map[string]any{"path": "", "pull": res}
	if p != "" {
		out["path"] = remotePrefix + id
	}
	writeJSON(w, 200, out)
}

// handleForgetChart drops one pulled chart from the cache.
func (s *server) handleForgetChart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := readBody(r, &req); err != nil {
		fail(w, 400, "bad request: %v", err)
		return
	}
	id, ok := strings.CutPrefix(req.Path, remotePrefix)
	if !ok || !reRemoteID.MatchString(id) {
		fail(w, 400, "not a remote chart")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.RemoveAll(s.pullDir(id)); err != nil {
		fail(w, 500, "cache: %v", err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
