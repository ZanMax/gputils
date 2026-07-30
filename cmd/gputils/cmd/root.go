package cmd

import (
	"github.com/spf13/cobra"
)

var configPath string

var rootCmd = &cobra.Command{
	Use:   "gputils",
	Short: "Unified NVIDIA GPU control and monitoring",
}

func init() {
	rootCmd.PersistentFlags().StringVarP(&configPath, "config", "c", "config.yaml", "path to config file")
	rootCmd.AddCommand(serveCmd, applyCmd, tuiCmd)
}

func Execute() error {
	return rootCmd.Execute()
}
