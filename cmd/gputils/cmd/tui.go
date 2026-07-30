package cmd

import (
	"errors"
	"io/fs"
	"log"

	"github.com/maxzanoga/gputils/internal/config"
	"github.com/maxzanoga/gputils/internal/tui"
	"github.com/spf13/cobra"
)

var tuiCmd = &cobra.Command{
	Use:   "tui",
	Short: "Interactive terminal UI",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, path, err := loadOptionalConfig(configPath)
		if err != nil {
			return err
		}
		mgr, err := ManagerFactory()
		if err != nil {
			return err
		}
		defer mgr.Shutdown()
		return tui.Run(mgr, cfg, path)
	},
}

func loadOptionalConfig(configPath string) (*config.Config, string, error) {
	cfg, err := config.Load(configPath)
	if err == nil {
		return cfg, configPath, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, "", err
	}
	log.Printf("gputils: no config at %s, settings changes will not be persisted", configPath)
	return nil, "", nil
}
