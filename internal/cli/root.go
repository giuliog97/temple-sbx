package cli

import "github.com/spf13/cobra"

var rootCmd = &cobra.Command{
	Use:          "temple-sbx",
	Short:        "Run sandboxed AI agents in microVMs",
	SilenceUsage: true,
}

func init() {
	rootCmd.AddCommand(runCmd)
	runCmd.Flags().Uint8Var(&cpus, "cpus", 2, "number of vCPUs")
	runCmd.Flags().Uint32Var(&memory, "memory", 1024, "memory in MiB")
}

func Execute() error {
	return rootCmd.Execute()
}
