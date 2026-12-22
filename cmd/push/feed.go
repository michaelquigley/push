package main

import (
	"errors"

	"github.com/michaelquigley/push/internal/feed"
	"github.com/spf13/cobra"
)

type feedCmd struct {
	cmd *cobra.Command
}

func newFeedCmd() *feedCmd {
	cmd := &cobra.Command{
		Use:   "feed --config FILE",
		Short: "import GitHub CI builds and releases into a depot, once",
		Long:  "Feed polls each GitHub source named in FILE once, and publishes any new Linux amd64 build into the depot.\nFILE is the publisher's own config, not the one the other commands read.",
		Args:  cobra.NoArgs,
	}
	command := &feedCmd{cmd: cmd}
	cmd.RunE = command.run
	return command
}

func init() {
	rootCmd.AddCommand(newFeedCmd().cmd)
}

func (c *feedCmd) run(_ *cobra.Command, _ []string) error {
	if configPath == "" {
		return errors.New("feed reads a config of its own, name it with --config")
	}
	// a scheduler runs this, and a failed poll is not a mistake in the command line.
	c.cmd.SilenceUsage = true
	cfg, err := feed.LoadConfig(configPath)
	if err != nil {
		return err
	}
	return feed.New(cfg).Run()
}
