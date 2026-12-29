package infracli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"time"

	"github.com/spf13/cobra"
)

// mailServerSection is mailservice.SectionID, kept here as text: this
// package signs in from outside and takes nothing of the mail service.
const mailServerSection = "mail.service"

var hostName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$`)

// SetMailServer says in the deployment's settings where its own mail server
// is (forge 23h-5): the name every receiving domain's MX record names, and
// its public address. It says whether anything changed.
func SetMailServer(ctx context.Context, c senderClient, host, address string) (bool, error) {
	if !hostName.MatchString(host) {
		return false, fmt.Errorf("%q is not a host's name, such as mail.example.com", host)
	}
	if a, err := netip.ParseAddr(address); err != nil || !a.Is4() || a.IsPrivate() || a.IsLoopback() || a.IsUnspecified() {
		return false, fmt.Errorf("%q is not a public IPv4 address", address)
	}
	raw, err := c.Post(ctx, "/config/get", map[string]string{"section": mailServerSection, "scope": "app"})
	if err != nil {
		return false, fmt.Errorf("reading the mail server setting: %w", err)
	}
	var have struct {
		Value    map[string]any `json:"value"`
		Revision int64          `json:"revision"`
	}
	if err := json.Unmarshal(raw, &have); err != nil {
		return false, fmt.Errorf("reading the mail server setting: %w", err)
	}
	if have.Value["host"] == host && have.Value["address"] == address {
		return false, nil
	}
	if _, err := c.Post(ctx, "/config/set", map[string]any{"section": mailServerSection, "scope": "app",
		"patch": map[string]string{"host": host, "address": address}, "revision": have.Revision}); err != nil {
		return false, fmt.Errorf("setting the mail server: %w", err)
	}
	return true, nil
}

// MailServerCommand is cli infra mail-server: where the deployment's own
// mail server is.
func MailServerCommand(use string) *cobra.Command {
	var server, username, host, address string
	c := &cobra.Command{
		Use:   use,
		Short: "Say where the deployment's own mail server is",
		Long: `Sign in to a running serve as --username (the password read from stdin's
first line, never from the command line) and set the mail server's name and
public address (the mail.service setting). From then on a super
administrator can have a domain's mail arrive there. Run again with the same
values it changes nothing.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), time.Minute)
			defer cancel()
			lc, err := SignedIn(ctx, server, username)
			if err != nil {
				return err
			}
			defer lc.Close()
			changed, err := SetMailServer(ctx, lc, host, address)
			if err != nil {
				return err
			}
			if changed {
				fmt.Fprintf(cmd.OutOrStdout(), "the mail server is %s at %s\n", host, address)
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), "the mail server's name and address are current")
			}
			return nil
		},
	}
	f := c.Flags()
	f.StringVar(&server, "server", "http://localhost:8080", "the server")
	f.StringVar(&username, "username", "", "the root tenant's administrator")
	f.StringVar(&host, "host", "", "the mail server's name, such as mail.example.com")
	f.StringVar(&address, "address", "", "its public IPv4 address")
	return c
}
