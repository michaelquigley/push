package feed

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/michaelquigley/df/dd"
	"github.com/michaelquigley/push/internal/config"
)

// Config is the publisher's configuration, separate from the installer's in internal/config.
type Config struct {
	Depot           string `dd:",+required"`
	GithubTokenFile string
	Feeds           []ProjectConfig `dd:",+required"`
}

// ProjectConfig describes one GitHub project. Ci and Release each name the depot entry that source
// publishes into, and either may be left out. Asset names the release asset of a project that packs
// its own archive, without a build record.
type ProjectConfig struct {
	Repository string `dd:",+required"`
	Workflow   string
	Binary     string `dd:",+required"`
	Ci         string
	Release    string
	Asset      string
}

// releaseArchive is the exact name of the asset to take from the release with the given tag.
func (p *ProjectConfig) releaseArchive(tag string) string {
	if p.Asset == "" {
		return fmt.Sprintf("%s-%s-%s.tar.gz", p.Binary, tag, feedPlatform)
	}
	return strings.NewReplacer("{version}", strings.TrimPrefix(tag, "v"), "{tag}", tag).Replace(p.Asset)
}

// simpleName is a filename that is safe as one element of a path or a URL.
var simpleName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// LoadConfig loads the publisher's configuration from the given path.
func LoadConfig(path string) (*Config, error) {
	cfg := &Config{}
	if err := dd.BindYAMLFile(cfg, path); err != nil {
		return nil, fmt.Errorf("loading feed config from '%s': %w", path, err)
	}
	var err error
	if cfg.Depot, err = config.ExpandTilde(cfg.Depot); err != nil {
		return nil, fmt.Errorf("expanding depot: %w", err)
	}
	if cfg.GithubTokenFile, err = config.ExpandTilde(cfg.GithubTokenFile); err != nil {
		return nil, fmt.Errorf("expanding github_token_file: %w", err)
	}
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("feed config '%s': %w", path, err)
	}
	return cfg, nil
}

func (c *Config) validate() error {
	if c.Depot == "" {
		return fmt.Errorf("depot is empty")
	}
	if len(c.Feeds) == 0 {
		return fmt.Errorf("at least one feed must be configured")
	}
	seen := make(map[string]bool)
	for _, p := range c.Feeds {
		owner, repo, _ := strings.Cut(p.Repository, "/")
		if !simpleName.MatchString(owner) || !simpleName.MatchString(repo) {
			return fmt.Errorf("repository '%s' is not of the form owner/name", p.Repository)
		}
		if !simpleName.MatchString(p.Binary) {
			return fmt.Errorf("'%s': binary '%s' is not a simple filename", p.Repository, p.Binary)
		}
		if p.Ci == "" && p.Release == "" {
			return fmt.Errorf("'%s': set ci, release or both", p.Repository)
		}
		if p.Ci != "" && !simpleName.MatchString(p.Workflow) {
			return fmt.Errorf("'%s': ci needs workflow to name a workflow file, not '%s'", p.Repository, p.Workflow)
		}
		if p.Asset != "" {
			if p.Ci != "" || p.Release == "" {
				return fmt.Errorf("'%s': asset is for a feed with release and without ci", p.Repository)
			}
			// the asset's name is the only place its bytes state a version.
			if !strings.Contains(p.Asset, "{version}") && !strings.Contains(p.Asset, "{tag}") {
				return fmt.Errorf("'%s': asset '%s' needs {version} or {tag}", p.Repository, p.Asset)
			}
		}
		for _, entry := range []string{p.Ci, p.Release} {
			if entry == "" {
				continue
			}
			if !simpleName.MatchString(entry) {
				return fmt.Errorf("'%s': depot entry '%s' is not a simple filename", p.Repository, entry)
			}
			if seen[entry] {
				return fmt.Errorf("depot entry '%s' is used twice", entry)
			}
			seen[entry] = true
		}
	}
	return nil
}
