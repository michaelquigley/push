package feed

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	const valid = `depot: /mnt/push
github_token_file: /etc/push/github-token
feeds:
  - repository: michaelquigley/mega
    workflow: ci.yml
    binary: mega
    ci: mega-ci
    release: mega-release
`
	tests := []struct {
		name    string
		old     string
		new     string
		wantErr string
	}{
		{name: "both sources"},
		{name: "ci alone", old: "    release: mega-release\n"},
		{name: "release alone", old: "    workflow: ci.yml\n    binary: mega\n    ci: mega-ci\n", new: "    binary: mega\n"},
		{name: "no source", old: "    ci: mega-ci\n    release: mega-release\n", wantErr: "set ci, release or both"},
		{name: "ci without workflow", old: "    workflow: ci.yml\n", wantErr: "ci needs workflow"},
		{name: "same destination", old: "mega-release", new: "mega-ci", wantErr: "used twice"},
		{name: "same destination in another feed", old: "    release: mega-release\n", new: "  - {repository: a/b, binary: b, release: mega-ci}\n", wantErr: "used twice"},
		{name: "path as binary", old: "binary: mega", new: "binary: ../mega", wantErr: "not a simple filename"},
		{name: "path as destination", old: "mega-release", new: "a/b", wantErr: "not a simple filename"},
		{name: "repository url", old: "michaelquigley/mega", new: "github.com/michaelquigley/mega", wantErr: "owner/name"},
		{name: "no depot", old: "depot: /mnt/push\n", wantErr: "Depot"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "feed.yaml")
			write(t, path, strings.Replace(valid, tt.old, tt.new, 1))
			_, err := LoadConfig(path)
			if tt.wantErr == "" {
				check(t, err)
			} else if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error is '%v', want one with '%s'", err, tt.wantErr)
			}
		})
	}
}
