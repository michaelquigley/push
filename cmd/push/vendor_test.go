package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/michaelquigley/push/internal/config"
	"github.com/michaelquigley/push/internal/platform"
	"github.com/michaelquigley/push/internal/sync"
)

func TestVendorKeepsItsLayout(t *testing.T) {
	dir := t.TempDir()
	depotRoot := filepath.Join(dir, "depot")
	source := filepath.Join(dir, "mega")
	cfgPath := filepath.Join(dir, "config.yaml")
	t.Setenv("USER", "someone")
	for path, body := range map[string]string{
		source:  "a build",
		cfgPath: fmt.Sprintf("depot: %s\ninstall_path: %s/bin\nstate_dir: %s/state\nbuilds:\n  - name: mega-local\n", depotRoot, dir, dir),
	} {
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := config.LoadFrom(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	previous := configPath
	t.Cleanup(func() { configPath = previous })
	vendor := func(version string) {
		t.Helper()
		rootCmd.SetArgs([]string{"vendor", source, "mega-local", "--version", version, "--config", cfgPath})
		if err := rootCmd.Execute(); err != nil {
			t.Fatal(err)
		}
	}
	vendor("v0.1.4")
	full := fmt.Sprintf("%x", sha256.Sum256([]byte("a build")))
	short := full[:8]
	root := filepath.Join(depotRoot, "mega-local")
	build := filepath.Join(root, "builds", short)
	info, err := os.Stat(filepath.Join(build, platform.Detect(), "mega-local"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0755 {
		t.Errorf("vendored with mode %v", info.Mode())
	}

	metaPath := filepath.Join(build, "build.json")
	data, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	// inspect the actual keys because the reader accepts both spellings.
	var fields map[string]string
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 7 || fields["sha"] != full || fields["short"] != short || fields["version"] != "v0.1.4" ||
		fields["message"] != "vendored" || fields["author"] != "someone" || fields["ref"] != "vendor" {
		t.Fatalf("unexpected build.json: %s", data)
	}
	if _, err := time.Parse(time.RFC3339, fields["time"]); err != nil {
		t.Fatal(err)
	}
	syncAndCheckMetadata(t, cfg, short, fields["time"], "vendored")

	// a different label and an aged identity make an accidental rewrite observable.
	latest := filepath.Join(root, "latest")
	before := short + ".100\n"
	if err := os.WriteFile(latest, []byte(before), 0644); err != nil {
		t.Fatal(err)
	}
	vendor("v0.1.5")
	for path, want := range map[string]string{latest: before, metaPath: string(data)} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("repeat vendor changed '%s': %s (%v)", path, got, err)
		}
	}
}

func syncAndCheckMetadata(t *testing.T, cfg *config.Config, short, stamp, message string) {
	t.Helper()
	build := cfg.Builds[0]
	result := sync.SyncOne(cfg, build)
	if result.Err != nil || !result.Updated {
		t.Fatalf("sync: %+v", result)
	}
	list, err := sync.ListBuilds(cfg, build.Name)
	if err != nil || len(list) == 0 {
		t.Fatalf("list: %v (%v)", list, err)
	}
	first := list[0]
	if !first.IsLatest || !first.IsActive || first.Meta.Short != short || first.Meta.Time != stamp || first.Meta.Message != message {
		t.Errorf("list has first build %+v, metadata %+v", first, first.Meta)
	}
	status := sync.StatusOne(cfg, build)
	if status.Status != sync.UpToDate || status.DepotMeta == nil || status.DepotMeta.Message != message {
		t.Errorf("status is %+v, metadata %+v", status, status.DepotMeta)
	}
}

func TestLegacyVendorMetadata(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		Depot: filepath.Join(dir, "depot"), StateDir: filepath.Join(dir, "state"),
		Builds: []config.BuildConfig{{Name: "tool", InstallPath: filepath.Join(dir, "bin")}},
	}
	root := filepath.Join(cfg.Depot, "tool")
	build := filepath.Join(root, "builds", "abcd1234")
	path := filepath.Join(build, "build.json")
	const legacy = `{"SHA":"abcd1234full","Short":"abcd1234","Message":"local copy","Author":"someone","Time":"2026-12-29T12:00:00Z","Ref":"vendor","Version":"v1.2.3"}`
	for file, body := range map[string]string{
		path: legacy,
		filepath.Join(build, platform.Detect(), "tool"):         "the tool",
		filepath.Join(root, "latest"):                           "abcd1234.100\n",
		filepath.Join(root, "builds", "00000001", "build.json"): `{"short":"00000001","time":"2026-12-28T12:00:00Z","message":"older build"}`,
	} {
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	syncAndCheckMetadata(t, cfg, "abcd1234", "2026-12-29T12:00:00Z", "local copy")
	meta, err := config.LoadBuildMeta(path)
	if err != nil || meta.SHA != "abcd1234full" || meta.Author != "someone" || meta.Ref != "vendor" || meta.Version != "v1.2.3" {
		t.Errorf("legacy metadata: %+v (%v)", meta, err)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != legacy {
		t.Errorf("legacy record changed to '%s' (%v)", after, err)
	}
}
