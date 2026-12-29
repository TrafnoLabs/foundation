package infracli

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/mail"
	"os"
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features/controlplane"
	"github.com/SgtFlame/foundation/backend/features/live/liveclient"
	"github.com/spf13/cobra"
)

// ContactsSpec is what to do about who is told of an outage (forge 72d-2).
type ContactsSpec struct {
	// Main and Backup are the addresses of the first two contacts, left
	// as they are when empty.
	Main, Backup string
	// Test has every contact who is told mailed by the host, and waits for
	// how it went.
	Test bool
	// AzureGiven notes that Azure was given the addresses of those told.
	AzureGiven bool
}

// ContactRow is a contact as the server has it.
type ContactRow struct {
	ID         string `json:"_id"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	Order      string `json:"order"`
	Enabled    bool   `json:"enabled"`
	TestAsked  string `json:"testAsked,omitempty"`
	AzureEmail string `json:"azureEmail,omitempty"`
}

// The first two contacts' records.
const (
	contactMain   = "contact_main"
	contactBackup = "contact_backup"
)

// Contacts does what spec says and gives everyone there is, main first.
func Contacts(ctx context.Context, c Live, spec ContactsSpec, wait time.Duration, progress io.Writer) ([]ContactRow, error) {
	have, err := contacts(ctx, c)
	if err != nil {
		return nil, err
	}
	send := func(command, id string, args map[string]any) error {
		args["entity"] = controlplane.EntityContact
		b, _ := json.Marshal(args)
		r, err := c.Send(ctx, liveclient.Command{Command: command, Target: id, Args: b, Actor: "alert-contacts"})
		if err != nil || !r.OK {
			return replyErr(command, r, err)
		}
		return nil
	}
	for _, w := range []struct{ id, name, order, email string }{
		{contactMain, "Main", "main", spec.Main}, {contactBackup, "Backup", "backup", spec.Backup},
	} {
		if w.email == "" {
			continue
		}
		if a, err := mail.ParseAddress(w.email); err != nil || a.Address != w.email {
			return nil, fmt.Errorf("%q is not an email address", w.email)
		}
		i := slices.IndexFunc(have, func(r ContactRow) bool { return r.ID == w.id })
		switch {
		case i < 0:
			err = send("record.create", w.id, map[string]any{"values": map[string]any{"name": w.name, "email": w.email, "order": w.order}})
		case have[i].Email != w.email || !have[i].Enabled:
			err = send("record.update", w.id, map[string]any{"set": map[string]any{"email": w.email, "enabled": true}})
		default:
			continue
		}
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(progress, "%s: %s\n", w.order, w.email)
	}
	if have, err = contacts(ctx, c); err != nil {
		return nil, err
	}
	if spec.Test {
		now := time.Now().UTC().Format(time.RFC3339)
		for _, r := range have {
			if r.Enabled {
				if err := send("record.update", r.ID, map[string]any{"set": map[string]any{"testAsked": now}}); err != nil {
					return have, err
				}
			}
		}
		if have, err = contacts(ctx, c); err != nil {
			return nil, err
		}
		if err := tested(ctx, c, have, wait, progress); err != nil {
			return have, err
		}
	}
	if spec.AzureGiven {
		for i, r := range have {
			given := ""
			if r.Enabled {
				given = r.Email
			}
			if given != r.AzureEmail {
				if err := send("record.update", r.ID, map[string]any{"set": map[string]any{"azureEmail": given}}); err != nil {
					return have, err
				}
				have[i].AzureEmail = given
			}
		}
	}
	return have, nil
}

func contacts(ctx context.Context, c Live) ([]ContactRow, error) {
	params, _ := json.Marshal(map[string]any{"entity": controlplane.EntityContact})
	raw, err := c.Snapshot(ctx, "records.list", params)
	if err != nil {
		return nil, err
	}
	out := []ContactRow{}
	for _, row := range liveclient.Rows(raw) {
		var r ContactRow
		if json.Unmarshal(row, &r) == nil {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b ContactRow) int {
		return cmp.Or(-cmp.Compare(a.Order, b.Order), cmp.Compare(a.ID, b.ID)) // main before backup
	})
	return out, nil
}

// tested follows the hosts' facts until one says how each test went.
func tested(ctx context.Context, c Live, asked []ContactRow, wait time.Duration, progress io.Writer) error {
	left := map[string]ContactRow{}
	for _, r := range asked {
		if r.Enabled {
			left[r.ID] = r
		}
	}
	if len(left) == 0 {
		return fmt.Errorf("nobody is told: give --to and --backup first")
	}
	failed := 0
	for deadline := time.Now().Add(wait); ; {
		params, _ := json.Marshal(map[string]any{"entity": controlplane.EntityHost})
		raw, err := c.Snapshot(ctx, "records.list", params)
		if err != nil {
			return err
		}
		for _, row := range liveclient.Rows(raw) {
			var h struct {
				Facts struct {
					Alerts struct {
						Tests map[string]struct{ Asked, SentAt, Error string } `json:"tests"`
					} `json:"alerts"`
				} `json:"facts"`
			}
			_ = json.Unmarshal(row, &h)
			for id, r := range left {
				switch t := h.Facts.Alerts.Tests[id]; {
				case t.Asked != r.TestAsked:
				case t.Error != "":
					fmt.Fprintf(progress, "%s: not sent: %s\n", r.Email, t.Error)
					failed++
					delete(left, id)
				default:
					fmt.Fprintf(progress, "%s: a test mail was sent\n", r.Email)
					delete(left, id)
				}
			}
		}
		if len(left) == 0 {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the host has not answered in %s: does its axiomd run with /etc/axiomd/watch.json?", wait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d test mails were not sent", failed)
	}
	return nil
}

// ContactsCommand is cli infra contacts: who is told of an outage.
func ContactsCommand(use string) *cobra.Command {
	var (
		server, username string
		spec             ContactsSpec
		wait             time.Duration
	)
	c := &cobra.Command{
		Use:   use,
		Short: "Show, set or test who is mailed when the deployment is down",
		Long: `Sign in to a running serve as --username (the password read from stdin's
first line, never from the command line), switch to the root tenant and
print its monContact records as JSON. --to and --backup set
the first two contacts' addresses, --test has the host mail everyone who is
told and waits for how it went, and --azure-given notes that Azure's own
alert was given their addresses. The Infrastructure app shows the same
under Alerts.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), wait+time.Minute)
			defer cancel()
			lc, err := SignedIn(ctx, server, username)
			if err != nil {
				return err
			}
			defer lc.Close()
			res, err := Contacts(ctx, lc, spec, wait, os.Stderr)
			out, _ := json.Marshal(res)
			fmt.Println(string(out))
			return err
		},
	}
	f := c.Flags()
	f.StringVar(&server, "server", "http://localhost:8080", "the server")
	f.StringVar(&username, "username", "", "the root tenant's administrator")
	f.StringVar(&spec.Main, "to", "", "the main contact's address")
	f.StringVar(&spec.Backup, "backup", "", "the backup contact's address")
	f.BoolVar(&spec.Test, "test", false, "send everyone who is told a test mail")
	f.BoolVar(&spec.AzureGiven, "azure-given", false, "note that Azure has the addresses of those told")
	f.DurationVar(&wait, "wait", 2*time.Minute, "how long to wait for the test mails")
	return c
}
