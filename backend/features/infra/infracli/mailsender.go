package infracli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"os"
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/spf13/cobra"
)

// MailSender is what the deployment's own mail is sent with (forge 23k-1):
// the identity.mail setting's fields, those empty left as they are.
type MailSender struct{ Connection, From, FromName, ReplyTo string }

// senderClient is what setting and testing the sender needs of a
// signed-in liveclient.
type senderClient interface {
	Live
	Post(ctx context.Context, path string, body any) ([]byte, error)
}

// SetMailSender gives the deployment's mail sender setting these values,
// and says whether anything changed.
func SetMailSender(ctx context.Context, c senderClient, want MailSender) (bool, error) {
	raw, err := c.Post(ctx, "/config/get", map[string]string{"section": guest.MailSectionID, "scope": "app"})
	if err != nil {
		return false, fmt.Errorf("reading the mail sender setting: %w", err)
	}
	var have struct {
		Value    map[string]any `json:"value"`
		Revision int64          `json:"revision"`
	}
	if err := json.Unmarshal(raw, &have); err != nil {
		return false, fmt.Errorf("reading the mail sender setting: %w", err)
	}
	patch := map[string]string{}
	for k, v := range map[string]string{"connection": want.Connection, "from": want.From, "fromName": want.FromName, "replyTo": want.ReplyTo} {
		if v != "" && have.Value[k] != v {
			patch[k] = v
		}
	}
	for _, k := range []string{"from", "replyTo"} {
		if a, err := mail.ParseAddress(patch[k]); patch[k] != "" && (err != nil || a.Address != patch[k]) {
			return false, fmt.Errorf("%q is not an email address", patch[k])
		}
	}
	if len(patch) == 0 {
		return false, nil
	}
	if _, err := c.Post(ctx, "/config/set", map[string]any{"section": guest.MailSectionID, "scope": "app", "patch": patch, "revision": have.Revision}); err != nil {
		return false, fmt.Errorf("setting the mail sender: %w", err)
	}
	return true, nil
}

// TestMailSender sends a test to an address through the deployment's mail
// sender, trying again for as long as wait: a provider's new credential can
// take minutes to work.
func TestMailSender(ctx context.Context, c senderClient, to string, wait, pause time.Duration, progress io.Writer) error {
	args, _ := json.Marshal(map[string]string{"to": to})
	for deadline := time.Now().Add(wait); ; {
		evs, err := c.Call(ctx, "identity.mail.test", args)
		if err != nil {
			return err
		}
		if len(evs) == 0 {
			return errors.New("the server did not say whether the mail was sent")
		}
		var res struct {
			OK    bool
			Error string
		}
		if err := json.Unmarshal(evs[len(evs)-1].Data, &res); err != nil {
			return err
		}
		if res.OK {
			return nil
		}
		if time.Now().Add(pause).After(deadline) {
			return fmt.Errorf("the test mail was not sent: %s", res.Error)
		}
		fmt.Fprintf(progress, "not sent yet (%s), trying again\n", res.Error)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
		}
	}
}

// MailSenderCommand is cli infra mail-sender: what the deployment's own
// mail is sent with.
func MailSenderCommand(use string) *cobra.Command {
	var (
		server, username, test string
		want                   MailSender
		wait                   time.Duration
	)
	c := &cobra.Command{
		Use:   use,
		Short: "Set and test what the deployment's own mail is sent with",
		Long: `Sign in to a running serve as --username (the password read from stdin's
first line, never from the command line) and set the deployment's mail
sender (the identity.mail setting): the root tenant's
mail.transport@1 connection that sign-in codes and invitations go out
through, as made by infra connect --type mail.smtp. A flag left out leaves
its field as it is. --test sends one mail with fixed words there and tries
again for --wait, since a provider's new password can take minutes to work.
Run again with the same values it changes nothing.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), wait+time.Minute)
			defer cancel()
			lc, err := SignedIn(ctx, server, username)
			if err != nil {
				return err
			}
			defer lc.Close()
			changed, err := SetMailSender(ctx, lc, want)
			if err != nil {
				return err
			}
			if changed {
				fmt.Fprintln(cmd.OutOrStdout(), "set the deployment's mail sender")
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), "the deployment's mail sender is current")
			}
			if test == "" {
				return nil
			}
			if err := TestMailSender(ctx, lc, test, wait, 15*time.Second, os.Stderr); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "sent a test to %s\n", test)
			return nil
		},
	}
	f := c.Flags()
	f.StringVar(&server, "server", "http://localhost:8080", "the server")
	f.StringVar(&username, "username", "", "the root tenant's administrator")
	f.StringVar(&want.Connection, "connection", "", "the root tenant's mail connection's id")
	f.StringVar(&want.From, "from", "", "the address mail comes from")
	f.StringVar(&want.FromName, "from-name", "", "the name it comes from")
	f.StringVar(&want.ReplyTo, "reply-to", "", "the address replies go to")
	f.StringVar(&test, "test", "", "send a test to this address")
	f.DurationVar(&wait, "wait", 5*time.Minute, "how long to keep trying the test")
	return c
}
