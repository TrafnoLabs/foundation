package cmd

import (
	"os"
	"path/filepath"

	"github.com/SgtFlame/foundation/backend/features/identity/identitycmd"
)

func init() {
	rootCmd.AddCommand(identitycmd.New(func() (string, error) {
		home, err := os.UserHomeDir()
		return filepath.Join(home, ".foundation"), err
	}))
}
