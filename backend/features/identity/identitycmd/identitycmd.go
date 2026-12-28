// Package identitycmd is the operator's commands for accounts, for the
// server's own machine: what is left when nobody can sign in (forge 88l-2).
// Both serve binaries have them.
package identitycmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/spf13/cobra"
)

// New is the identity command; dataDir is where serve keeps its data when
// no --data-dir says so.
func New(dataDir func() (string, error)) *cobra.Command {
	var dir, app string
	cmd := &cobra.Command{Use: "identity", Short: "Help with accounts on the server's own machine"}
	reset := &cobra.Command{
		Use:   "reset-second-step <username>",
		Short: "Take away an account's two-factor sign-in, for a person who lost it",
		Long: `Take away an account's authenticator apps, passkeys and recovery codes, end its
sessions, and make its next sign-in set up a new second step. The password
stays as it is. A Super Administrator does the same for others in
Administration › Users; this is for when none can sign in. serve may run. The password of a PostgreSQL database is
$FOUNDATION_DB_PASSWORD.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := app
			if path == "" {
				if dir == "" {
					var err error
					if dir, err = dataDir(); err != nil {
						return err
					}
				}
				path = filepath.Join(dir, "app.db")
			}
			if !strings.Contains(path, "://") {
				if _, err := os.Stat(path); err != nil {
					return fmt.Errorf("no database at %s: %w", path, err)
				}
			}
			gdb, err := db.Open(db.WithPath(path), db.WithPassword(os.Getenv("FOUNDATION_DB_PASSWORD")))
			if err != nil {
				return err
			}
			if sql, err := gdb.DB(); err == nil {
				defer sql.Close()
			}
			var u identity.User
			if err := gdb.Where("username = ?", strings.ToLower(strings.TrimSpace(args[0]))).Limit(1).Find(&u).Error; err != nil {
				return err
			}
			if u.ID == 0 {
				return fmt.Errorf("there is no account %q", args[0])
			}
			if err := (factors.Keeper{DB: gdb}).Reset(cmd.Context(), identity.Sessions{DB: gdb}, u); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s has no second step now and is signed out everywhere. The next sign-in, with the password, sets up a new one.\n", u.Username)
			return nil
		},
	}
	reset.Flags().StringVar(&dir, "data-dir", "", "serve's data directory")
	reset.Flags().StringVar(&app, "app-db", "", "the application database, as serve's --app-db (default <data-dir>/app.db)")
	cmd.AddCommand(reset)
	return cmd
}
