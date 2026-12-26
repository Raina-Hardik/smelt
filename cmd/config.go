package cmd

import (
	_ "embed"
	"errors"
	"fmt"
	"os"

	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

// defaultConfig is written by `smelt config init`.
//
//go:embed config.yaml.example
var defaultConfig []byte

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Manage smelt configuration",
	Long:  "Manage smelt configuration.",
}

var configInitCmd = &cobra.Command{
	Use:   "init",
	Short: "Write a default config.yaml to the current directory",
	Long: `Write a default config.yaml to the current working directory.
Fails if config.yaml already exists; use --force to overwrite.`,
	RunE: runConfigInit,
}

func init() {
	configInitCmd.Flags().Bool("force", false, "overwrite an existing config.yaml")
	configCmd.AddCommand(configInitCmd)
	rootCmd.AddCommand(configCmd)
}

func runConfigInit(cmd *cobra.Command, args []string) error {
	force, _ := cmd.Flags().GetBool("force")
	const target = "config.yaml"

	if !force {
		if _, err := os.Stat(target); err == nil {
			return fmt.Errorf("%s already exists; use --force to overwrite", target)
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("stat %s: %w", target, err)
		}
	}

	if err := os.WriteFile(target, defaultConfig, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", target, err)
	}

	log.Info().Str("path", target).Msg("config written")
	fmt.Printf("wrote %s\n", target)
	return nil
}
