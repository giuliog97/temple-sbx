package cli

import (
	"fmt"
	"log"

	"github.com/giuliog97/temple-sbx/internal/image"
	"github.com/giuliog97/temple-sbx/internal/krun"
	"github.com/spf13/cobra"
)

// target refers to the image and command args.
type target struct {
	ref  string
	args []string
}

// targets maps the target names to their image + command
var targets = map[string]target{
	"shell": {ref: "docker.io/library/ubuntu:24.04", args: []string{"/bin/bash"}},
}

var (
	cpus   uint8
	memory uint32
)

var runCmd = &cobra.Command{
	Use:   "run <target> [path]",
	Short: "Boot a sandbox and start its target",
	Args:  cobra.MaximumNArgs(2),
	RunE:  run,
}

func run(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return cmd.Help()
	}

	t, ok := targets[args[0]]
	if !ok {
		return fmt.Errorf("unknown target %q", args[0])
	}

	b, err := image.Pull(t.ref)
	if err != nil {
		return fmt.Errorf("prepare image: %w", err)
	}

	cfg := krun.Config{
		RootfsDir: b.Rootfs,
		Args:      t.args,
		Env:       b.Env,
		VCPUs:     cpus,
		RAMMiB:    memory,
	}

	log.Printf("Booting (%d vCPUs, %d MiB)...", cfg.VCPUs, cfg.RAMMiB)

	if err := krun.Run(cfg); err != nil {
		return fmt.Errorf("start VM: %w", err)
	}

	return nil
}
