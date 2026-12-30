package feed

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelquigley/push/internal/config"
	"github.com/michaelquigley/push/internal/depot"
	"github.com/michaelquigley/push/internal/platform"
	"github.com/michaelquigley/push/internal/sync"
)

const (
	testRepo  = "someone/tool"
	testToken = "dummy-token"
	commitA   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	commitB   = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

type object = map[string]any

// fixture stands in for GitHub: an API, and a second server that downloads are redirected to. The
// two differ only by port, where Go's own client would let authorization through.
type fixture struct {
	t         *testing.T
	runs      []object
	artifacts map[int64][]object
	release   object
	content   map[string][]byte // by the API path of the download
	stall     map[string]bool
	downloads []string
	feed      *Feed
}

func newFixture(t *testing.T) *fixture {
	fx := &fixture{t: t, artifacts: map[int64][]object{}, content: map[string][]byte{}, stall: map[string]bool{}}

	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("authorization followed the redirect to storage")
		}
		body := fx.content[r.URL.Path]
		if fx.stall[r.URL.Path] {
			w.Header().Set("Content-Length", fmt.Sprint(len(body)))
			w.Write(body[:len(body)/2])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		w.Write(body)
	}))
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/repos/"+testRepo)
		if strings.HasPrefix(path, "/actions/") {
			if r.Header.Get("Authorization") != "Bearer "+testToken {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		} else if r.Header.Get("Authorization") != "" {
			t.Errorf("authorization sent to '%s'", path)
		}
		var runId int64
		switch {
		case path == "/actions/workflows/ci.yml/runs":
			if q := r.URL.Query(); q.Get("event") != "push" || q.Get("status") != "success" {
				t.Errorf("unexpected run query '%s'", r.URL.RawQuery)
			}
			fx.answer(w, object{"workflow_runs": fx.page(r)})
		case path == "/releases/latest" && fx.release != nil:
			fx.answer(w, fx.release)
		case fx.content[r.URL.Path] != nil:
			fx.downloads = append(fx.downloads, path)
			http.Redirect(w, r, storage.URL+r.URL.Path+"?signature=secret", http.StatusFound)
		case scan(path, "/actions/runs/%d/artifacts", &runId):
			fx.answer(w, object{"artifacts": fx.artifacts[runId]})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(api.Close)
	t.Cleanup(storage.Close)

	tokenFile := filepath.Join(t.TempDir(), "token")
	write(t, tokenFile, testToken+"\n")
	fx.feed = New(&Config{
		Depot:           t.TempDir(),
		GithubTokenFile: tokenFile,
		Feeds:           []ProjectConfig{{Repository: testRepo, Workflow: "ci.yml", Binary: "tool", Ci: "tool-ci", Release: "tool-release"}},
	})
	fx.feed.github = newGithubClient(api.URL)
	return fx
}

func scan(path, format string, id *int64) bool {
	_, err := fmt.Sscanf(path, format, id)
	return err == nil
}

func (fx *fixture) answer(w http.ResponseWriter, body object) {
	if err := json.NewEncoder(w).Encode(body); err != nil {
		fx.t.Error(err)
	}
}

func (fx *fixture) page(r *http.Request) []object {
	var page, size int
	fmt.Sscan(r.URL.Query().Get("page"), &page)
	fmt.Sscan(r.URL.Query().Get("per_page"), &size)
	start := min((page-1)*size, len(fx.runs))
	return fx.runs[start:min(start+size, len(fx.runs))]
}

// addRun lists a successful push run. The run's id is its number plus 1000.
func (fx *fixture) addRun(number int64, headBranch, commit string) object {
	run := object{
		"id": number + 1000, "run_number": number, "event": "push", "conclusion": "success",
		"head_branch": headBranch, "head_sha": commit,
		"repository": object{"full_name": testRepo}, "head_repository": object{"full_name": testRepo},
		"display_title": fmt.Sprintf("commit for run %d", number), "created_at": "2026-12-22T15:57:55Z",
		"html_url": fmt.Sprintf("https://github.com/%s/actions/runs/%d", testRepo, number+1000),
	}
	fx.runs = append(fx.runs, run)
	return run
}

// addArtifact gives a run the artifact a project's CI keeps.
func (fx *fixture) addArtifact(number int64, tarball []byte) object {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, err := zw.Create("tool-linux-amd64.tar.gz")
	check(fx.t, err)
	_, err = f.Write(tarball)
	check(fx.t, err)
	check(fx.t, zw.Close())

	id := number + 2000 + int64(len(fx.artifacts[number+1000]))*1000
	fx.content[fmt.Sprintf("/repos/%s/actions/artifacts/%d/zip", testRepo, id)] = buf.Bytes()
	artifact := object{"id": id, "name": "tool-linux-amd64", "expired": false, "digest": digest(buf.Bytes())}
	fx.artifacts[number+1000] = append(fx.artifacts[number+1000], artifact)
	return artifact
}

func (fx *fixture) publishRelease(tag string, assetId int64, tarball []byte) {
	fx.content[fmt.Sprintf("/repos/%s/releases/assets/%d", testRepo, assetId)] = tarball
	fx.release = object{
		"tag_name": tag, "draft": false, "prerelease": false, "published_at": "2026-12-22T18:00:00Z",
		"html_url": "https://github.com/" + testRepo + "/releases/tag/" + tag,
		"assets": []object{
			{"id": assetId + 1, "name": "checksums.txt", "digest": nil},
			{"id": assetId, "name": "tool-" + tag + "-linux-amd64.tar.gz", "digest": digest(tarball)},
		},
	}
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func record(version, commit, ref string) string {
	return fmt.Sprintf(`{"version":%q,"commit":%q,"ref":%q,"target":"linux/amd64"}`, version, commit, ref)
}

type entry struct {
	header tar.Header
	body   string
}

func file(name, body string) entry {
	return entry{tar.Header{Name: name, Typeflag: tar.TypeReg, Size: int64(len(body)), Mode: 0755}, body}
}

func pack(t *testing.T, entries ...entry) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		check(t, tw.WriteHeader(&e.header))
		_, err := tw.Write([]byte(e.body))
		check(t, err)
	}
	check(t, tw.Close())
	check(t, gz.Close())
	return buf.Bytes()
}

// build is an archive as ci/archive.sh packs it.
func build(t *testing.T, body, version, commit, ref string) []byte {
	return pack(t, file("tool", body), file("README.md", "read me"), file("build.json", record(version, commit, ref)))
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, path, body string) {
	t.Helper()
	check(t, os.MkdirAll(filepath.Dir(path), 0755))
	check(t, os.WriteFile(path, []byte(body), 0644))
}

func (fx *fixture) wantPublished(entry string, want publication) {
	fx.t.Helper()
	got, err := currentPublication(fx.feed.cfg.Depot, entry)
	check(fx.t, err)
	if got == nil {
		fx.t.Fatalf("'%s' has no build", entry)
	}
	got.Sha, got.Short, got.Message, got.Time, got.Source, got.Target = "", "", "", "", "", ""
	if *got != want {
		fx.t.Fatalf("'%s' is %+v, want %+v", entry, *got, want)
	}
}

// snapshot maps every file under dir to its content.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	check(t, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		files[path] = string(data)
		return err
	}))
	return files
}

// client is a machine that follows one depot entry with the stock installer.
type client struct {
	cfg *config.Config
}

func newClient(t *testing.T, depot, entry string) *client {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	write(t, path, fmt.Sprintf("depot: %s\ninstall_path: %s/bin\nstate_dir: %s/state\nbuilds:\n  - name: %s\n", depot, dir, dir, entry))
	cfg, err := config.LoadFrom(path)
	check(t, err)
	return &client{cfg: cfg}
}

// installs reports whether this host is one the feed's builds are for. Elsewhere the stock installer
// rightly finds nothing to install.
func installs() bool {
	return platform.Detect() == feedPlatform
}

func (c *client) wantInstalled(t *testing.T, body string, updated bool) {
	t.Helper()
	if !installs() {
		return
	}
	result := sync.SyncAll(c.cfg)[0]
	check(t, result.Err)
	if result.Updated != updated {
		t.Errorf("updated is %v, want %v", result.Updated, updated)
	}
	path := filepath.Join(c.cfg.Builds[0].InstallPath, "tool")
	got, err := os.ReadFile(path)
	check(t, err)
	if string(got) != body {
		t.Errorf("installed '%s', want '%s'", digest(got), digest([]byte(body)))
	}
	info, err := os.Stat(path)
	check(t, err)
	if info.Mode().Perm() != 0755 {
		t.Errorf("installed with mode %v", info.Mode())
	}
}

func TestCiTakesTheHighestRunWithABuild(t *testing.T) {
	fx := newFixture(t)
	// the tag's run 42 finished after main's run 43 for the same commit, so it is listed first.
	fx.addRun(42, "v0.1.4", commitA)
	fx.addArtifact(42, build(t, "from the tag", "v0.1.4", commitA, "refs/tags/v0.1.4"))
	fx.addRun(43, "main", commitA)
	fx.addArtifact(43, build(t, "from main", "v0.1.4", commitA, "refs/heads/main"))
	// a green branch whose name looks like a tag's keeps no artifact.
	fx.addRun(44, "v2", commitB)
	// none of these may be considered, though each has an artifact.
	fx.addRun(45, "main", commitB)["event"] = "pull_request"
	fx.addRun(46, "main", commitB)["head_repository"] = object{"full_name": "stranger/tool"}
	fx.addRun(47, "topic", commitB)
	fx.addRun(48, "main", commitB)["conclusion"] = "failure"
	fx.addRun(49, "", commitB)["head_branch"] = nil
	for number := int64(45); number <= 49; number++ {
		fx.addArtifact(number, build(t, "never", "v0.1.5", commitB, "refs/heads/main"))
	}

	check(t, fx.feed.Run())
	fx.wantPublished("tool-ci", publication{Version: "v0.1.4", Commit: commitA, Ref: "refs/heads/main", RunNumber: 43})
	machine := newClient(t, fx.feed.cfg.Depot, "tool-ci")
	machine.wantInstalled(t, "from main", true)

	list, err := sync.ListBuilds(machine.cfg, "tool-ci")
	check(t, err)
	if len(list) != 1 || !list[0].IsLatest || list[0].IsActive != installs() || list[0].Meta.Message != "commit for run 43" ||
		list[0].Meta.Time != "2026-12-22T15:57:55Z" || len(list[0].Meta.Short) != 8 {
		t.Errorf("push list would show %+v", list[0].Meta)
	}

	// a later run with the same bytes moves the record, not the client.
	// the identity is aged first, since one rewritten within the same second would look untouched.
	latest := filepath.Join(fx.feed.cfg.Depot, "tool-ci", "latest")
	before := list[0].Meta.Short + ".100\n"
	write(t, latest, before)
	machine.wantInstalled(t, "from main", true)
	fx.addRun(50, "v0.1.5", commitB)
	fx.addArtifact(50, build(t, "from main", "v0.1.5", commitB, "refs/tags/v0.1.5"))
	check(t, fx.feed.Run())
	fx.wantPublished("tool-ci", publication{Version: "v0.1.5", Commit: commitB, Ref: "refs/tags/v0.1.5", RunNumber: 50})
	after, err := os.ReadFile(latest)
	check(t, err)
	if string(after) != before {
		t.Errorf("latest moved from '%s' to '%s'", before, after)
	}
	machine.wantInstalled(t, "from main", false)

	check(t, fx.feed.Run())
	if len(fx.downloads) != 2 {
		t.Errorf("downloads are %v, want one each for runs 43 and 50", fx.downloads)
	}
}

func TestCiLooksPastTheFirstPage(t *testing.T) {
	fx := newFixture(t)
	for number := int64(250); number > 1; number-- {
		fx.addRun(number, "topic", commitB)
	}
	fx.addRun(1, "main", commitA)
	fx.addArtifact(1, build(t, "the first", "v0.1.4", commitA, "refs/heads/main"))
	check(t, fx.feed.Run())
	fx.wantPublished("tool-ci", publication{Version: "v0.1.4", Commit: commitA, Ref: "refs/heads/main", RunNumber: 1})
}

func TestReleaseFollowsPublication(t *testing.T) {
	fx := newFixture(t)
	// a draft is absent from the latest release, so there is only the tag's run to be tempted by.
	fx.addRun(42, "v0.1.4", commitA)
	fx.addArtifact(42, build(t, "from CI", "v0.1.4", commitA, "refs/tags/v0.1.4"))
	check(t, fx.feed.Run())
	if _, err := os.Stat(filepath.Join(fx.feed.cfg.Depot, "tool-release")); !os.IsNotExist(err) {
		t.Fatalf("a release appeared before publication: %v", err)
	}

	fx.publishRelease("v0.1.4", 7, build(t, "from the release", "v0.1.4", commitA, "refs/tags/v0.1.4"))
	check(t, fx.feed.Run())
	check(t, fx.feed.Run())
	want := publication{Version: "v0.1.4", Commit: commitA, Ref: "refs/tags/v0.1.4", AssetId: 7}
	fx.wantPublished("tool-release", want)
	if len(fx.downloads) != 2 {
		t.Errorf("downloads are %v, want one from each source", fx.downloads)
	}
	newClient(t, fx.feed.cfg.Depot, "tool-release").wantInstalled(t, "from the release", true)
	newClient(t, fx.feed.cfg.Depot, "tool-ci").wantInstalled(t, "from CI", true)

	for _, flag := range []string{"draft", "prerelease"} {
		fx.publishRelease("v0.2.0", 8, build(t, "too early", "v0.2.0", commitB, "refs/tags/v0.2.0"))
		fx.release[flag] = true
		if fx.feed.Run() == nil {
			t.Errorf("a %s was accepted", flag)
		}
	}
	fx.release = nil
	if fx.feed.Run() == nil {
		t.Error("a release that went away was not reported")
	}
	fx.wantPublished("tool-release", want)
}

func TestTokenAffectsCiAlone(t *testing.T) {
	for name, token := range map[string]string{"expired": "expired-token", "empty": "\n", "missing": ""} {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t)
			fx.publishRelease("v0.1.4", 7, build(t, "from the release", "v0.1.4", commitA, "refs/tags/v0.1.4"))
			if token == "" {
				check(t, os.Remove(fx.feed.cfg.GithubTokenFile))
			} else {
				write(t, fx.feed.cfg.GithubTokenFile, token)
			}
			if fx.feed.Run() == nil {
				t.Error("the failure was not reported")
			}
			fx.wantPublished("tool-release", publication{Version: "v0.1.4", Commit: commitA, Ref: "refs/tags/v0.1.4", AssetId: 7})
		})
	}
}

func TestStalledDownloadStopsOneSource(t *testing.T) {
	fx := newFixture(t)
	fx.addRun(43, "main", commitA)
	artifact := fx.addArtifact(43, build(t, "from main", "v0.1.4", commitA, "refs/heads/main"))
	path := fmt.Sprintf("/repos/%s/actions/artifacts/%d/zip", testRepo, artifact["id"])
	fx.stall[path] = true
	fx.publishRelease("v0.1.4", 7, build(t, "from the release", "v0.1.4", commitA, "refs/tags/v0.1.4"))

	fx.feed.timeout = 500 * time.Millisecond
	if fx.feed.Run() == nil {
		t.Error("the stall was not reported")
	}
	if _, err := os.Stat(filepath.Join(fx.feed.cfg.Depot, "tool-ci")); !os.IsNotExist(err) {
		t.Errorf("the stalled source left something in the depot: %v", err)
	}
	fx.wantPublished("tool-release", publication{Version: "v0.1.4", Commit: commitA, Ref: "refs/tags/v0.1.4", AssetId: 7})

	// neither the redirect's signature nor the token may reach the log.
	err := fx.feed.poll(fx.feed.sources()[0])
	if err == nil || strings.Contains(err.Error(), "signature") || strings.Contains(err.Error(), testToken) {
		t.Errorf("unexpected error '%v'", err)
	}
}

func TestBadBuildLeavesTheLastGoodOne(t *testing.T) {
	good := record("v0.1.5", commitB, "refs/heads/main")
	link := entry{header: tar.Header{Name: "tool", Typeflag: tar.TypeSymlink, Linkname: "/bin/sh"}}
	tests := []struct {
		name    string
		wantErr string
		branch  string
		tar     []byte
		change  func(fx *fixture, artifact object)
	}{
		{name: "digest", wantErr: "not GitHub's digest", change: func(_ *fixture, a object) { a["digest"] = digest([]byte("other")) }},
		{name: "no digest", wantErr: "not GitHub's digest ''", change: func(_ *fixture, a object) { a["digest"] = nil }},
		{name: "expired", wantErr: "has expired", change: func(_ *fixture, a object) { a["expired"] = true }},
		{name: "ambiguous", wantErr: "2 artifacts", change: func(fx *fixture, _ object) { fx.addArtifact(44, []byte("another")) }},
		{name: "not an archive", wantErr: "reading the archive", tar: []byte("not gzip")},
		{name: "no binary", wantErr: "no 'tool'", tar: pack(t, file("build.json", good))},
		{name: "no record", wantErr: "no 'build.json'", tar: pack(t, file("tool", "bad"))},
		{name: "two binaries", wantErr: "two entries named 'tool'", tar: pack(t, file("tool", "bad"), file("tool", "bad"), file("build.json", good))},
		{name: "two records", wantErr: "two entries named 'build.json'", tar: pack(t, file("tool", "bad"), file("build.json", good), file("build.json", good))},
		{name: "link", wantErr: "not a regular file", tar: pack(t, link, file("build.json", good))},
		{name: "commit", wantErr: "not the run's", tar: build(t, "bad", "v0.1.5", commitA, "refs/heads/main")},
		{name: "developer build", wantErr: "not a stamp", tar: build(t, "bad", "v0.1.x [developer build]", commitB, "refs/heads/main")},
		{name: "target", wantErr: "linux/arm64", tar: pack(t, file("tool", "bad"), file("build.json", strings.Replace(good, "amd64", "arm64", 1)))},
		{name: "ref is not the run's", wantErr: "not 'refs/heads/main'", tar: build(t, "bad", "v0.1.5", commitB, "refs/tags/v0.1.5")},
		{name: "a branch called v2", wantErr: "of 'refs/heads/v2'", branch: "v2", tar: build(t, "bad", "v2", commitB, "refs/heads/v2")},
		{name: "a tag's version", wantErr: "not the tag 'v0.1.5'", branch: "v0.1.5", tar: build(t, "bad", "v0.1.6", commitB, "refs/tags/v0.1.5")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fx := newFixture(t)
			fx.addRun(42, "main", commitA)
			fx.addArtifact(42, build(t, "good", "v0.1.4", commitA, "refs/heads/main"))
			check(t, fx.feed.Run())
			before := snapshot(t, fx.feed.cfg.Depot)

			// an older run with a good build must not be used in the bad one's place.
			fx.addRun(43, "main", commitB)
			fx.addArtifact(43, build(t, "in between", "v0.1.5", commitB, "refs/heads/main"))
			branch, tarball := "main", tt.tar
			if tt.branch != "" {
				branch = tt.branch
			}
			if tarball == nil {
				tarball = build(t, "bad", "v0.1.5", commitB, "refs/heads/main")
			}
			fx.addRun(44, branch, commitB)
			artifact := fx.addArtifact(44, tarball)
			if tt.change != nil {
				tt.change(fx, artifact)
			}
			err := fx.feed.poll(fx.feed.sources()[0])
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error is '%v', want one with '%s'", err, tt.wantErr)
			}
			if after := snapshot(t, fx.feed.cfg.Depot); fmt.Sprint(after) != fmt.Sprint(before) {
				t.Errorf("the depot changed from %v to %v", before, after)
			}
		})
	}
}

func TestBadReleaseLeavesTheLastGoodOne(t *testing.T) {
	fx := newFixture(t)
	fx.publishRelease("v0.1.4", 7, build(t, "good", "v0.1.4", commitA, "refs/tags/v0.1.4"))
	check(t, fx.feed.Run())
	before := snapshot(t, fx.feed.cfg.Depot)

	// main's build of a tagged commit carries the tag's version, and is still not the release.
	fx.publishRelease("v0.1.5", 9, build(t, "bad", "v0.1.5", commitB, "refs/heads/main"))
	if fx.feed.Run() == nil {
		t.Error("a build of main was accepted as a release")
	}
	fx.release["assets"] = []object{}
	if fx.feed.Run() == nil {
		t.Error("a release without its archive was not reported")
	}
	if after := snapshot(t, fx.feed.cfg.Depot); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Errorf("the depot changed from %v to %v", before, after)
	}
}

// followOwnArchive points the feed at a project that packs its own archive.
func (fx *fixture) followOwnArchive(asset string) {
	fx.feed.cfg.Feeds = []ProjectConfig{{Repository: testRepo, Binary: "tool", Release: "tool", Asset: asset}}
}

// publishOwnRelease publishes a release whose archive has a name of the project's choosing.
func (fx *fixture) publishOwnRelease(tag string, assetId int64, name string, tarball []byte) {
	fx.publishRelease(tag, assetId, tarball)
	fx.release["assets"].([]object)[1]["name"] = name
}

func TestAssetTakesOverAVendoredEntry(t *testing.T) {
	fx := newFixture(t)
	fx.followOwnArchive("tool_{version}_linux_amd64.tar.gz")
	depotRoot := fx.feed.cfg.Depot

	// older versions of push vendor wrote their records with capitalized keys.
	const vendored = "vendored by hand"
	sum := strings.TrimPrefix(digest([]byte(vendored)), "sha256:")
	short := sum[:8]
	buildDir := filepath.Join(depotRoot, "tool", "builds", short)
	write(t, filepath.Join(buildDir, feedPlatform, "tool"), vendored)
	check(t, os.Chmod(filepath.Join(buildDir, feedPlatform, "tool"), 0755))
	write(t, filepath.Join(buildDir, "build.json"), fmt.Sprintf(
		`{"SHA":%q,"Short":%q,"Message":"vendored","Author":"someone","Time":"2026-12-01T12:00:00Z","Ref":"vendor","Version":"v2.0.10"}`, sum, short))
	write(t, filepath.Join(depotRoot, "tool", "latest"), short+".100\n")
	machine := newClient(t, depotRoot, "tool")
	machine.wantInstalled(t, vendored, true)

	own := pack(t, file("CHANGELOG.md", "changes"), file("LICENSE", "license"), file("README.md", "read me"), file("tool", "from the release"))
	fx.publishOwnRelease("v2.0.13", 7, "tool_2.0.13_linux_amd64.tar.gz", own)
	check(t, fx.feed.Run())
	fx.wantPublished("tool", publication{Version: "v2.0.13", Ref: "refs/tags/v2.0.13", AssetId: 7})
	current, err := currentPublication(depotRoot, "tool")
	check(t, err)
	if current.Target != feedTarget {
		t.Errorf("target is '%s', want '%s'", current.Target, feedTarget)
	}
	machine.wantInstalled(t, "from the release", true)

	check(t, fx.feed.Run())
	if len(fx.downloads) != 1 {
		t.Errorf("downloads are %v, want one", fx.downloads)
	}
	machine.wantInstalled(t, "from the release", false)
}

func TestAssetTakesOverIdenticalVendoredBytes(t *testing.T) {
	fx := newFixture(t)
	fx.followOwnArchive("tool_{version}_linux_amd64.tar.gz")
	root := fx.feed.cfg.Depot
	source := filepath.Join(t.TempDir(), "local")
	for i := 0; i < keepBuilds+1; i++ {
		write(t, source, fmt.Sprintf("build %d", i))
		_, err := depot.Vendor(root, source, "tool", depot.VendorOptions{})
		check(t, err)
	}
	const body = "same bytes"
	write(t, source, body)
	vendored, err := depot.Vendor(root, source, "tool", depot.VendorOptions{})
	check(t, err)
	// age the timestamp so the client can observe the change of identity.
	write(t, vendored.LatestPath, vendored.Short+".100\n")
	machine := newClient(t, root, "tool")
	machine.wantInstalled(t, body, true)

	fx.publishOwnRelease("v2.0.13", 7, "tool_2.0.13_linux_amd64.tar.gz", pack(t, file("tool", body)))
	check(t, fx.feed.Run())
	fx.wantPublished("tool", publication{Version: "v2.0.13", Ref: "refs/tags/v2.0.13", AssetId: 7})
	kept, err := os.ReadDir(filepath.Join(root, "tool", "builds"))
	check(t, err)
	if len(kept) != keepBuilds {
		t.Errorf("takeover kept %d builds, want %d", len(kept), keepBuilds)
	}
	machine.wantInstalled(t, body, true)
	check(t, fx.feed.Run())
	if len(fx.downloads) != 1 {
		t.Errorf("downloads are %v, want one", fx.downloads)
	}
	machine.wantInstalled(t, body, false)
}

func TestAssetIgnoresAForeignBuildRecord(t *testing.T) {
	fx := newFixture(t)
	fx.followOwnArchive("tool-{tag}.tar.gz")
	foreign := file("build.json", "not a record")
	fx.publishOwnRelease("v2.0.13", 7, "tool-v2.0.13.tar.gz", pack(t, foreign, file("tool", "from the release"), foreign))
	check(t, fx.feed.Run())
	fx.wantPublished("tool", publication{Version: "v2.0.13", Ref: "refs/tags/v2.0.13", AssetId: 7})
}

func TestAssetIsTheOnlyWayAroundTheRecord(t *testing.T) {
	fx := newFixture(t)
	fx.publishRelease("v2.0.13", 7, pack(t, file("tool", "no record"), file("README.md", "read me")))
	fx.feed.cfg.Feeds = []ProjectConfig{{Repository: testRepo, Binary: "tool", Release: "tool"}}
	err := fx.feed.poll(fx.feed.sources()[0])
	if err == nil || !strings.Contains(err.Error(), "no 'build.json'") {
		t.Errorf("error is '%v', want the missing record", err)
	}
}

func TestBadAssetLeavesTheLastGoodOne(t *testing.T) {
	const name = "tool_2.0.13_linux_amd64.tar.gz"
	good := pack(t, file("tool", "bad"))
	link := entry{header: tar.Header{Name: "tool", Typeflag: tar.TypeSymlink, Linkname: "/bin/sh"}}
	tests := []struct {
		name    string
		wantErr string
		asset   string
		tar     []byte
		change  func(release, asset object)
	}{
		{name: "another version's asset", wantErr: "has no '" + name + "'", asset: "tool_2.0.12_linux_amd64.tar.gz", tar: good},
		{name: "the house name", wantErr: "has no '" + name + "'", asset: "tool-v2.0.13-linux-amd64.tar.gz", tar: good},
		{name: "digest", wantErr: "not GitHub's digest", asset: name, tar: good, change: func(_, a object) { a["digest"] = nil }},
		{name: "prerelease", wantErr: "a prerelease", asset: name, tar: good, change: func(r, _ object) { r["prerelease"] = true }},
		{name: "no binary", wantErr: "no 'tool'", asset: name, tar: pack(t, file("bin/tool", "bad"))},
		{name: "two binaries", wantErr: "two entries named 'tool'", asset: name, tar: pack(t, file("tool", "bad"), file("tool", "bad"))},
		{name: "link", wantErr: "not a regular file", asset: name, tar: pack(t, link)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fx := newFixture(t)
			fx.followOwnArchive("tool_{version}_linux_amd64.tar.gz")
			fx.publishOwnRelease("v2.0.12", 7, "tool_2.0.12_linux_amd64.tar.gz", pack(t, file("tool", "good")))
			check(t, fx.feed.Run())
			before := snapshot(t, fx.feed.cfg.Depot)

			fx.publishOwnRelease("v2.0.13", 9, tt.asset, tt.tar)
			if tt.change != nil {
				tt.change(fx.release, fx.release["assets"].([]object)[1])
			}
			err := fx.feed.poll(fx.feed.sources()[0])
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error is '%v', want one with '%s'", err, tt.wantErr)
			}
			if after := snapshot(t, fx.feed.cfg.Depot); fmt.Sprint(after) != fmt.Sprint(before) {
				t.Errorf("the depot changed from %v to %v", before, after)
			}
		})
	}
}

func TestPublishKeepsFiveBuildsOfItsOwnEntry(t *testing.T) {
	fx := newFixture(t)
	depotRoot := fx.feed.cfg.Depot
	for i := range 7 {
		for _, entry := range []string{"tool", "tool-ci"} {
			dir := filepath.Join(depotRoot, entry, "builds", fmt.Sprintf("0000000%d", i))
			write(t, filepath.Join(dir, "build.json"), "{}")
			published := time.Now().Add(time.Duration(i-10) * time.Hour)
			check(t, os.Chtimes(dir, published, published))
		}
	}
	fx.addRun(43, "main", commitA)
	fx.addArtifact(43, build(t, "from main", "v0.1.4", commitA, "refs/heads/main"))
	check(t, fx.feed.Run())

	current, err := currentPublication(depotRoot, "tool-ci")
	check(t, err)
	kept, err := filepath.Glob(filepath.Join(depotRoot, "tool-ci", "builds", "*"))
	check(t, err)
	names := map[string]bool{}
	for _, path := range kept {
		names[filepath.Base(path)] = true
	}
	for _, want := range []string{current.Short, "00000003", "00000004", "00000005", "00000006"} {
		if !names[want] {
			t.Errorf("'%s' was pruned", want)
		}
	}
	if len(names) != 5 {
		t.Errorf("%d builds were kept, want 5", len(names))
	}
	if manual, _ := filepath.Glob(filepath.Join(depotRoot, "tool", "builds", "*")); len(manual) != 7 {
		t.Errorf("%d manual builds are left, want 7", len(manual))
	}
}

func TestAbsentDepotIsNotCreated(t *testing.T) {
	fx := newFixture(t)
	fx.feed.cfg.Depot = filepath.Join(t.TempDir(), "unmounted")
	if fx.feed.Run() == nil {
		t.Error("an absent depot was not reported")
	}
	if _, err := os.Stat(fx.feed.cfg.Depot); !os.IsNotExist(err) {
		t.Errorf("the depot was created: %v", err)
	}
}
