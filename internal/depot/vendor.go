package depot

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/michaelquigley/df/dd"
	"github.com/michaelquigley/push/internal/config"
	"github.com/michaelquigley/push/internal/platform"
)

// VendorOptions supplies optional labels for a local build.
type VendorOptions struct {
	Version string
	Message string
}

// VendorResult describes the content and the files written for it.
type VendorResult struct {
	SHA        string
	Short      string
	Skipped    bool
	BinaryPath string
	MetaPath   string
	LatestPath string
	Identity   string
}

// Vendor stages a local binary under the entry's name on the current platform,
// leaving the original metadata intact on a repeat of the latest build.
func Vendor(root, source, name string, opts VendorOptions) (*VendorResult, error) {
	info, err := os.Stat(source)
	if err != nil {
		return nil, fmt.Errorf("stat '%s': %w", source, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("'%s' is not a regular file", source)
	}
	hash, err := HashFile(source)
	if err != nil {
		return nil, fmt.Errorf("hashing '%s': %w", source, err)
	}
	short := hash[:8]
	result := &VendorResult{SHA: hash, Short: short, LatestPath: filepath.Join(root, name, "latest")}
	latest, err := os.ReadFile(result.LatestPath)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("reading latest: %w", err)
	}
	if strings.HasPrefix(strings.TrimSpace(string(latest)), short+".") {
		result.Skipped = true
		return result, nil
	}

	dir := filepath.Join(root, name, "builds", short)
	result.BinaryPath = filepath.Join(dir, platform.Detect(), name)
	if err := CopyBinary(source, result.BinaryPath); err != nil {
		return nil, fmt.Errorf("copying binary: %w", err)
	}

	now := time.Now()
	meta := config.BuildMeta{
		SHA:     hash,
		Short:   short,
		Message: cmp.Or(opts.Message, "vendored"),
		Author:  cmp.Or(os.Getenv("USER"), "unknown"),
		Time:    now.Format(time.RFC3339),
		Ref:     "vendor",
		Version: cmp.Or(opts.Version, short),
	}
	data, err := dd.UnbindJSON(&meta)
	if err != nil {
		return nil, fmt.Errorf("marshaling build metadata: %w", err)
	}
	result.MetaPath = filepath.Join(dir, "build.json")
	if err := WriteFile(result.MetaPath, append(data, '\n')); err != nil {
		return nil, fmt.Errorf("writing build.json: %w", err)
	}
	result.Identity = fmt.Sprintf("%s.%d", short, now.Unix())
	if err := WriteFile(result.LatestPath, []byte(result.Identity+"\n")); err != nil {
		return nil, fmt.Errorf("writing latest: %w", err)
	}
	return result, nil
}
