package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/michaelquigley/df/dl"
	"github.com/michaelquigley/push/internal/depot"
	"github.com/michaelquigley/push/internal/platform"
	"github.com/spf13/cobra"
)

type vendorCmd struct {
	cmd     *cobra.Command
	version string
	message string
}

func newVendorCmd() *vendorCmd {
	cmd := &cobra.Command{
		Use:   "vendor <binary> <name>",
		Short: "stage a third-party binary into the depot",
		Args:  cobra.ExactArgs(2),
	}
	command := &vendorCmd{cmd: cmd}
	cmd.RunE = command.run
	cmd.Flags().StringVar(&command.version, "version", "", "version label (default: short hash)")
	cmd.Flags().StringVar(&command.message, "message", "", "build message (default: 'vendored')")
	return command
}

func init() {
	rootCmd.AddCommand(newVendorCmd().cmd)
}

func (c *vendorCmd) run(_ *cobra.Command, args []string) error {
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	binaryPath := args[0]
	depotName := args[1]

	// expand leading ~/
	if strings.HasPrefix(binaryPath, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("resolving home directory: %w", err)
		}
		binaryPath = filepath.Join(home, binaryPath[2:])
	}

	// validate source
	info, err := os.Stat(binaryPath)
	if err != nil {
		return fmt.Errorf("stat '%s': %w", binaryPath, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("'%s' is not a regular file", binaryPath)
	}

	// hash the binary
	fullHash, err := depot.HashFile(binaryPath)
	if err != nil {
		return fmt.Errorf("hashing '%s': %w", binaryPath, err)
	}
	short := fullHash[:8]
	dl.Infof("sha-256 of '%s': %s (short '%s')", binaryPath, fullHash, short)

	// check if depot already has this version as latest
	latestPath := filepath.Join(cfg.Depot, depotName, "latest")
	if data, err := os.ReadFile(latestPath); err == nil {
		current := strings.TrimSpace(string(data))
		if strings.HasPrefix(current, short+".") {
			dl.Infof("'%s' already at current version '%s'", depotName, short)
			return nil
		}
	}

	// atomic copy into platform directory, under the depot name
	dstPath := filepath.Join(cfg.Depot, depotName, "builds", short, platform.Detect(), depotName)
	if err := depot.CopyBinary(binaryPath, dstPath); err != nil {
		return fmt.Errorf("copying binary: %w", err)
	}
	dl.Infof("installed '%s' to '%s'", binaryPath, dstPath)

	// write build.json
	author := os.Getenv("USER")
	if author == "" {
		author = "unknown"
	}

	msg := c.message
	if msg == "" {
		msg = "vendored"
	}
	ver := c.version
	if ver == "" {
		ver = short
	}

	meta := struct {
		SHA     string `json:"SHA"`
		Short   string `json:"Short"`
		Message string `json:"Message"`
		Author  string `json:"Author"`
		Time    string `json:"Time"`
		Ref     string `json:"Ref"`
		Version string `json:"Version"`
	}{
		SHA:     fullHash,
		Short:   short,
		Message: msg,
		Author:  author,
		Time:    time.Now().Format(time.RFC3339),
		Ref:     "vendor",
		Version: ver,
	}

	metaBytes, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling build metadata: %w", err)
	}
	metaPath := filepath.Join(cfg.Depot, depotName, "builds", short, "build.json")
	if err := os.WriteFile(metaPath, append(metaBytes, '\n'), 0644); err != nil {
		return fmt.Errorf("writing build.json: %w", err)
	}
	dl.Infof("wrote '%s'", metaPath)

	// write latest
	identity := fmt.Sprintf("%s.%d", short, time.Now().Unix())
	if err := os.WriteFile(latestPath, []byte(identity+"\n"), 0644); err != nil {
		return fmt.Errorf("writing latest: %w", err)
	}
	dl.Infof("updated '%s' to '%s'", latestPath, identity)

	return nil
}
