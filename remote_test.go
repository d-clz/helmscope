package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteRefCheck(t *testing.T) {
	ok := []remoteRef{
		{"oci://nexus.tpb.vn/helm/app", "1.4.0"},
		{"oci://localhost:5000/charts/app", ""},
		{"nexus/app", ">=1.2.0 <2.0.0"},
		{"nexus/app", "~1.4 || ^2"},
		{"https://nexus.tpb.vn/repository/helm/app-1.4.0.tgz", ""},
	}
	for _, r := range ok {
		if err := r.check(); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}
	bad := []remoteRef{
		{"", ""}, {"app", ""}, {"--post-renderer=x/y", ""}, {"-x/app", ""}, {"../charts/web", ""}, {"/etc/passwd", ""},
		{"a/b/c", ""}, {"nexus/app --untar", ""}, {"file:///etc/x.tgz", ""}, {"git::https://h/x.tgz", ""},
		{"oci://", ""}, {"oci://host", ""}, {"oci://user:pw@host/app", ""}, {"oci://host/app:1.0", ""},
		{"https://host/index.yaml", ""}, {"https://host/a.tgz?token=x", ""}, {"https://host/a.tgz", "1.0"},
		{"nexus/app", "1.0\n--untar"}, {"nexus/app", "$(id)"},
	}
	for _, r := range bad {
		if r.check() == nil {
			t.Errorf("%+v should be refused", r)
		}
	}
}

type pullResp struct {
	Path string     `json:"path"`
	Pull *runResult `json:"pull"`
}

func TestRemoteChart(t *testing.T) {
	needUnix(t)
	s, mux := testServer(t)
	s.cfg.PullArgs = "--ca-file /etc/ssl/corp.pem"
	pull := func(ref, ver string, refresh bool) (r pullResp) {
		t.Helper()
		call(t, mux, "POST", "/api/chart/pull", pullReq{remoteRef{ref, ver}, refresh}, &r)
		return
	}
	const ref = "oci://nexus.tpb.vn/helm/web"
	a := pull(ref, "1.4.0", false)
	if a.Path == "" || a.Pull == nil || !strings.Contains(a.Pull.Stderr, "pull "+ref+" --version=1.4.0 --destination ") || !strings.Contains(a.Pull.Stderr, "--ca-file /etc/ssl/corp.pem") {
		t.Fatalf("pull: %+v %+v", a, a.Pull)
	}
	if again := pull(ref, "1.4.0", false); again.Path != a.Path || again.Pull != nil {
		t.Errorf("second open should use the cache: %+v", again)
	}
	b := pull(ref, "1.5.0", false)
	if b.Path == a.Path || b.Pull == nil {
		t.Errorf("another version must be pulled separately: %+v", b)
	}

	var cf chartFiles
	call(t, mux, "GET", "/api/chart/files?path="+b.Path, nil, &cf)
	if cf.Version != "1.5.0" || cf.Files["web/templates/deployment.yaml"] == "" {
		t.Errorf("files: %s %v", cf.Version, keys(cf.Files))
	}
	var res runResult
	call(t, mux, "POST", "/api/render", renderReq{Chart: a.Path, Release: "demo", Namespace: "apps"}, &res)
	if !res.OK || !strings.Contains(res.Stderr, "web-1.4.0.tgz") || !strings.Contains(res.Cmd, "template demo "+ref+" --version 1.4.0 --namespace apps") {
		t.Errorf("render: %+v", res)
	}
	var charts []chartRef
	call(t, mux, "GET", "/api/charts", nil, &charts)
	if len(charts) != 3 || charts[1].Kind != "remote" || charts[1].Version != "1.4.0" || charts[1].Remote.Ref != ref || charts[2].Version != "1.5.0" {
		t.Errorf("list: %+v", charts)
	}

	// a failed refresh reports the error and keeps the old copy
	t.Setenv("HELMSCOPE_TEST_PULL_FAIL", "1")
	if r := pull(ref, "1.4.0", true); r.Path != a.Path || r.Pull == nil || r.Pull.OK {
		t.Errorf("failed refresh: %+v", r)
	}
	if code := call(t, mux, "GET", "/api/chart/files?path="+a.Path, nil, &cf); code != 200 {
		t.Errorf("old copy lost after failed refresh: %d", code)
	}
	if r := pull("nexus/other", "", false); r.Path != "" || r.Pull == nil || !strings.Contains(r.Pull.Stderr, "not found") {
		t.Errorf("failed pull: %+v", r)
	}

	var e apiError
	call(t, mux, "POST", "/api/chart/forget", map[string]string{"path": a.Path}, nil)
	if code := call(t, mux, "GET", "/api/chart/files?path="+a.Path, nil, &e); code != 400 || !strings.Contains(e.Error, "pull it again") {
		t.Errorf("after forget: %d %+v", code, e)
	}
	for _, p := range []string{"remote:../../x", "remote:", "charts/web"} {
		if code := call(t, mux, "POST", "/api/chart/forget", map[string]string{"path": p}, &e); code != 400 {
			t.Errorf("forget %q: %d", p, code)
		}
	}
	ents, _ := os.ReadDir(filepath.Join(s.cfg.CacheDir, "pull"))
	if len(ents) != 1 {
		t.Errorf("scratch dirs left behind: %v", ents)
	}
}

// Bumping a release's version must not serve the previous version's source.
func TestHelmfileFetchCache(t *testing.T) {
	needUnix(t)
	_, mux := testServer(t)
	type resp struct {
		Chart *chartFiles `json:"chart"`
		Fetch *runResult  `json:"fetch"`
	}
	get := func(ver string, refresh bool) (r resp) {
		t.Helper()
		call(t, mux, "POST", "/api/helmfile/chart", helmfileReq{File: "helmfile.yaml", Release: "redis-shared", Namespace: "platform", Chart: "nexus/redis", Version: ver, Refresh: refresh}, &r)
		return
	}
	for _, c := range []struct {
		ver            string
		refresh, fetch bool
	}{{"18.1.0", false, true}, {"18.1.0", false, false}, {"18.2.0", false, true}, {"18.2.0", true, true}} {
		if r := get(c.ver, c.refresh); r.Chart == nil || (r.Fetch != nil) != c.fetch {
			t.Errorf("%+v: fetch=%v", c, r.Fetch)
		}
	}
	t.Setenv("HELMSCOPE_TEST_PULL_FAIL", "1")
	if r := get("18.2.0", true); r.Chart == nil || r.Fetch == nil || r.Fetch.OK {
		t.Errorf("failed refresh should keep the cached chart: %+v", r)
	}
}
