package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/michaelquigley/df/dl"
	"github.com/michaelquigley/push/internal/depot"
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

	result, err := depot.Vendor(cfg.Depot, binaryPath, depotName, depot.VendorOptions{
		Version: c.version,
		Message: c.message,
	})
	if err != nil {
		return err
	}
	dl.Infof("sha-256 of '%s': '%s' (short '%s')", binaryPath, result.SHA, result.Short)
	if result.Skipped {
		dl.Infof("'%s' already points to build '%s'", depotName, result.Short)
		return nil
	}
	dl.Infof("staged '%s' at '%s'", binaryPath, result.BinaryPath)
	dl.Infof("wrote '%s'", result.MetaPath)
	dl.Infof("updated '%s' to '%s'", result.LatestPath, result.Identity)
	return nil
}
