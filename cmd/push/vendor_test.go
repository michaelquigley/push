package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// vendor names the installed file after the depot entry, whatever the source is called.
func TestVendorKeepsItsLayout(t *testing.T) {
	dir := t.TempDir()
	depotRoot := filepath.Join(dir, "depot")
	source := filepath.Join(dir, "mega")
	config := filepath.Join(dir, "config.yaml")
	for path, body := range map[string]string{
		source: "a build",
		config: fmt.Sprintf("depot: %s\ninstall_path: %s/bin\nbuilds:\n  - name: mega-local\n", depotRoot, dir),
	} {
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { configPath = "" }()
	vendor := func() string {
		t.Helper()
		rootCmd.SetArgs([]string{"vendor", source, "mega-local", "--version", "v0.1.4", "--config", config})
		if err := rootCmd.Execute(); err != nil {
			t.Fatal(err)
		}
		latest, err := os.ReadFile(filepath.Join(depotRoot, "mega-local", "latest"))
		if err != nil {
			t.Fatal(err)
		}
		return string(latest)
	}

	latest := vendor()
	short, _, _ := strings.Cut(latest, ".")
	builds, _ := filepath.Glob(filepath.Join(depotRoot, "mega-local", "builds", short, "*", "*"))
	if len(builds) != 1 || filepath.Base(builds[0]) != "mega-local" {
		t.Fatalf("vendored files are %v", builds)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(builds[0])
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0755 {
			t.Errorf("vendored with mode %v", info.Mode())
		}
	}
	meta, err := os.ReadFile(filepath.Join(depotRoot, "mega-local", "builds", short, "build.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"Version": "v0.1.4"`, `"Message": "vendored"`, `"Ref": "vendor"`} {
		if !strings.Contains(string(meta), want) {
			t.Errorf("build.json has no %s: %s", want, meta)
		}
	}
	if again := vendor(); again != latest {
		t.Errorf("latest moved from '%s' to '%s'", latest, again)
	}
}
