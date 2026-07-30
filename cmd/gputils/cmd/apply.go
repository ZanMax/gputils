package cmd

import (
	"github.com/maxzanoga/gputils/internal/config"
	"github.com/maxzanoga/gputils/internal/controller"
	"github.com/spf13/cobra"
)

var applyCmd = &cobra.Command{
	Use:   "apply",
	Short: "Apply power and fan settings once and exit",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(configPath)
		if err != nil {
			return err
		}
		mgr, err := ManagerFactory()
		if err != nil {
			return err
		}
		defer mgr.Shutdown()
		ctrl := controller.New(mgr, cfg)
		ctrl.ApplyPowerOnce()
		ctrl.Tick(true)
		return nil
	},
}
