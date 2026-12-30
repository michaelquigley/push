package feed

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/michaelquigley/df/dd"
	"github.com/michaelquigley/push/internal/depot"
)

// publication is the build.json the feed writes into the depot. It extends what ci/deploy.sh writes
// and uses the same lowercase keys. RunNumber or AssetId says which build this was, so that a later
// poll can tell without downloading it again.
type publication struct {
	Sha       string
	Short     string
	Message   string
	Time      string
	Ref       string
	Version   string
	Target    string
	Commit    string `dd:",+omitempty"`
	Source    string
	RunNumber int64 `dd:",+omitempty"`
	AssetId   int64 `dd:",+omitempty"`
}

func newPublication(build *buildRecord) *publication {
	return &publication{Version: build.Version, Commit: build.Commit, Ref: build.Ref, Target: build.Target}
}

// currentPublication reads the record that the entry's latest points at. It returns nil for an entry
// that has never had a build.
func currentPublication(depotRoot, entry string) (*publication, error) {
	identity, err := os.ReadFile(filepath.Join(depotRoot, entry, "latest"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	short, _, _ := strings.Cut(strings.TrimSpace(string(identity)), ".")
	current := &publication{}
	if err := dd.BindJSONFile(current, filepath.Join(depotRoot, entry, "builds", short, "build.json")); err != nil {
		return nil, fmt.Errorf("reading the published build's record: %w", err)
	}
	return current, nil
}

// publish puts a verified binary and its record into the entry, moves latest to it and prunes.
func publish(depotRoot, entry, binary, stagedPath string, next, current *publication) error {
	hash, err := depot.HashFile(stagedPath)
	if err != nil {
		return err
	}
	next.Sha, next.Short = hash, hash[:8]
	// only a prior feed publication guarantees the feed's layout and retention.
	// taking over a vendored entry must still prune, even when the bytes match.
	sameFeedContent := current != nil && (current.RunNumber != 0 || current.AssetId != 0) && current.Sha == hash

	buildDir := filepath.Join(depotRoot, entry, "builds", next.Short)
	if !sameFeedContent {
		if err := depot.CopyBinary(stagedPath, filepath.Join(buildDir, feedPlatform, binary)); err != nil {
			return fmt.Errorf("copying the binary: %w", err)
		}
	}
	data, err := dd.UnbindJSON(next)
	if err != nil {
		return err
	}
	if err := depot.WriteFile(filepath.Join(buildDir, "build.json"), append(data, '\n')); err != nil {
		return fmt.Errorf("writing build.json: %w", err)
	}
	if sameFeedContent {
		return nil
	}
	identity := fmt.Sprintf("%s.%d\n", next.Short, time.Now().Unix())
	if err := depot.WriteFile(filepath.Join(depotRoot, entry, "latest"), []byte(identity)); err != nil {
		return fmt.Errorf("writing latest: %w", err)
	}
	if err := prune(filepath.Join(depotRoot, entry, "builds"), next.Short); err != nil {
		return fmt.Errorf("published, but pruning old builds failed: %w", err)
	}
	return nil
}

// prune keeps the current build and the most recently published others, up to keepBuilds in all.
// Replacing a build's record touches its directory, so modification times are publication order.
func prune(buildsDir, current string) error {
	entries, err := os.ReadDir(buildsDir)
	if err != nil {
		return err
	}
	var others []fs.FileInfo
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == current {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		others = append(others, info)
	}
	sort.Slice(others, func(i, j int) bool { return others[i].ModTime().After(others[j].ModTime()) })
	for i := keepBuilds - 1; i < len(others); i++ {
		if err := os.RemoveAll(filepath.Join(buildsDir, others[i].Name())); err != nil {
			return err
		}
	}
	return nil
}
