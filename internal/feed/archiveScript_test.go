package feed

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// give the caller a detached HEAD distinct from the checkout supplying ci/archive.sh.
// only the commit id is read, so the fixture needs no history or git identity.
func archiveProject(t *testing.T) string {
	t.Helper()
	if !installs() {
		t.Skip("the packer runs a linux/amd64 program")
	}
	dir := t.TempDir()
	check(t, exec.Command("git", "init", "-q", dir).Run())
	write(t, filepath.Join(dir, ".git", "HEAD"), commitA+"\n")
	return dir
}

func archiveCommand(t *testing.T, dir, ref string, extras ...string) *exec.Cmd {
	t.Helper()
	script, err := filepath.Abs("../../ci/archive.sh")
	check(t, err)
	cmd := exec.Command(script, append([]string{"./bin/tool"}, extras...)...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "GITHUB_REF="+ref)
	return cmd
}

func TestArchiveScriptThroughFeed(t *testing.T) {
	dir := archiveProject(t)
	write(t, filepath.Join(dir, "CHANGELOG.md"), "changes")
	write(t, filepath.Join(dir, "docs/current/guide.md"), "guide")

	// use a real push/build version command. a main build can already carry
	// the tag's version, so only the full ref distinguishes these two runs.
	const pkg = "github.com/michaelquigley/push/build"
	flags := "-s -w -X " + pkg + ".Version=v1.2.3 -X " + pkg + ".Hash=" + commitA
	binary := filepath.Join(dir, "bin/tool")
	if out, err := exec.Command("go", "build", "-ldflags", flags, "-o", binary, "../../cmd/push").CombinedOutput(); err != nil {
		t.Fatalf("building tool: %v\n%s", err, out)
	}
	original, err := os.ReadFile(binary)
	check(t, err)

	for _, ref := range []string{"refs/heads/main", "refs/tags/v1.2.3"} {
		t.Run(ref, func(t *testing.T) {
			cmd := archiveCommand(t, dir, ref, "CHANGELOG.md", "docs/current")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("archiving: %v\n%s", err, out)
			}
			data, err := os.ReadFile(filepath.Join(dir, "tool-linux-amd64.tar.gz"))
			check(t, err)
			checkArchive(t, data, ref)

			fx := newFixture(t)
			fx.addRun(1, filepath.Base(ref), commitA)
			fx.addArtifact(1, data)
			fx.addRun(2, "v2", commitB) // a branch without a retained artifact
			if ref == "refs/tags/v1.2.3" {
				fx.publishRelease("v1.2.3", 7, data)
			}
			check(t, fx.feed.Run())
			newClient(t, fx.feed.cfg.Depot, "tool-ci").wantInstalled(t, string(original), true)
			if ref == "refs/tags/v1.2.3" {
				newClient(t, fx.feed.cfg.Depot, "tool-release").wantInstalled(t, string(original), true)
			}
		})
	}
}

// check what a person unpacking the download gets, including the files the feed ignores.
func checkArchive(t *testing.T, data []byte, ref string) {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(data))
	check(t, err)
	defer gz.Close()
	tr := tar.NewReader(gz)
	files := map[string]string{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		check(t, err)
		if h.Name == "tool" {
			if h.Mode != 0755 {
				t.Errorf("tool mode '%o', want '755'", h.Mode)
			}
		} else if h.Typeflag == tar.TypeReg {
			body, err := io.ReadAll(tr)
			check(t, err)
			files[h.Name] = string(body)
		}
	}
	if files["CHANGELOG.md"] != "changes" || files["docs/current/guide.md"] != "guide" {
		t.Errorf("missing project files in '%v'", files)
	}
	var got map[string]string
	check(t, json.Unmarshal([]byte(files["build.json"]), &got))
	want := map[string]string{"version": "v1.2.3", "commit": commitA, "ref": ref, "target": "linux/amd64"}
	if !maps.Equal(got, want) {
		t.Errorf("build.json is '%v', want '%v'", got, want)
	}
}

func TestArchiveScriptChecks(t *testing.T) {
	dir := archiveProject(t)
	t.Setenv("HOME", dir)
	write(t, filepath.Join(dir, "build.json"), "unrelated")
	const version = "version:  v1.2.3\ncommit:   " + commitA + "\ntarget:   linux/amd64\n"
	const main = "refs/heads/main"
	for _, tt := range []struct {
		name, ref, output, wantErr string
		extras                     []string
	}{
		{"binary alone", main, version, "", nil},
		{"missing stamp", main, "", "invalid version", nil},
		{"developer", main, "version:  v0.0.x [developer build]\n", "invalid version", nil},
		{"wrong checkout", main, strings.Replace(version, commitA, commitB, 1), "HEAD", nil},
		{"wrong target", main, strings.Replace(version, "amd64", "arm64", 1), "linux/amd64", nil},
		{"wrong tag", "refs/tags/v1.2.4", version, "does not match", nil},
		{"missing ref", "", version, "GITHUB_REF", nil},
		{"extra record", main, version, "invalid archive path", []string{"./build.json"}},
		{"extra binary", main, version, "invalid archive path", []string{"tool"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tool := filepath.Join(dir, "bin/tool")
			write(t, tool, `#!/bin/sh
set -eu
test "$1" = version
test -z "$(ls -A)"
test -d "$HOME"
test "$HOME" != "$PWD"
test -z "$(ls -A "$HOME")"
test -z "${GITHUB_REF:-}"
cat <<'STAMP'
`+tt.output+"STAMP\n")
			check(t, os.Chmod(tool, 0755))
			out, err := archiveCommand(t, dir, tt.ref, tt.extras...).CombinedOutput()
			if (err != nil) != (tt.wantErr != "") || !strings.Contains(string(out), tt.wantErr) {
				t.Fatalf("expected archive diagnostic containing '%s', got '%s': %v", tt.wantErr, out, err)
			}
		})
	}
}
