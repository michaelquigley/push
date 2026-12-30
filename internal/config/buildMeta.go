package config

import (
	"fmt"
	"strings"

	"github.com/michaelquigley/df/dd"
)

// BuildMeta mirrors build.json in the depot.
type BuildMeta struct {
	SHA     string
	Short   string
	Message string
	Author  string
	Time    string
	Ref     string
	Version string
}

// LoadBuildMeta also accepts the Go field names written by older versions
// of push vendor. The lowercase spelling wins if both occur.
func LoadBuildMeta(path string) (*BuildMeta, error) {
	var record struct {
		Fields map[string]any `dd:",+extra"`
	}
	if err := dd.BindJSONFile(&record, path); err != nil {
		return nil, fmt.Errorf("loading build metadata from '%s': %w", path, err)
	}
	for _, old := range []string{"SHA", "Short", "Message", "Author", "Time", "Ref", "Version"} {
		value, ok := record.Fields[old]
		if !ok {
			continue
		}
		key := strings.ToLower(old)
		if _, present := record.Fields[key]; !present {
			record.Fields[key] = value
		}
	}
	meta, err := dd.New[BuildMeta](record.Fields)
	if err != nil {
		return nil, fmt.Errorf("loading build metadata from '%s': %w", path, err)
	}
	return meta, nil
}
