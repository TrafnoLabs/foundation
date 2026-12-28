package identity

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
)

// Somebody who kept secrets before the rule was there has the notice's days,
// then sets up a second step when signing in (forge 88l-4).
func TestSecretsNotice(t *testing.T) {
	s, _, u := testSessions(t)
	ctx := context.Background()
	var m Membership
	if err := s.DB.First(&m, "user_id = ?", u.ID).Error; err != nil {
		t.Fatal(err)
	}
	kept := []Kept{{UserID: u.ID, What: "the connection “Work”"}, {UserID: u.ID, What: "the connection “Work”"}, {UserID: 0, What: "x"}}
	now := time.Now()
	InstallSecretRule(&SecretRule{DB: s.DB, NoticeDays: 14, Now: func() time.Time { return now },
		Kept: func(context.Context) ([]Kept, error) { return kept, nil }})
	t.Cleanup(func() { InstallSecretRule(nil) })
	p := features.Principal{Kind: features.PrincipalUser, UserID: u.ID, TenantID: m.TenantID}
	if err := MayKeepSecrets(ctx, p); !NeedsStep(err) || SecretsStatus(err) != 403 {
		t.Fatalf("with no second step: %v", err)
	}
	for _, other := range []features.Principal{features.ServicePrincipal(1), features.AppPrincipal(1, "mail")} {
		if err := MayKeepSecrets(ctx, other); err != nil {
			t.Errorf("%s: %v", other.Kind, err)
		}
	}
	if what, _ := KeptBy(ctx, u.ID); len(what) != 1 {
		t.Errorf("kept: %v", what)
	}
	signIn := func() *Step {
		t.Helper()
		var fresh User
		if err := s.DB.First(&fresh, u.ID).Error; err != nil {
			t.Fatal(err)
		}
		_, step, err := s.Begin(ctx, fresh, m.TenantID)
		if err != nil {
			t.Fatal(err)
		}
		return step
	}
	if signIn() != nil {
		t.Fatal("asked before any notice")
	}
	for i, want := range []int{1, 0} {
		if told, _, err := NoticeSecrets(ctx); err != nil || len(told) != want {
			t.Fatalf("notice %d told %d: %v", i, len(told), err)
		}
	}
	now = now.AddDate(0, 0, 13)
	if signIn() != nil {
		t.Fatal("asked on day 13")
	}
	now = now.AddDate(0, 0, 2)
	if step := signIn(); step == nil || !step.SetUp {
		t.Fatalf("on day 15: %+v", step)
	}
	was := kept
	kept = nil // they took it out
	if signIn() != nil {
		t.Fatal("asked though nothing is kept")
	}
	kept = was
	at := now
	if err := s.DB.Create(&Factor{UserID: u.ID, Kind: FactorApp, ConfirmedAt: &at}).Error; err != nil {
		t.Fatal(err)
	}
	if err := MayKeepSecrets(ctx, p); err != nil {
		t.Fatalf("with a second step: %v", err)
	}
	if told, _, _ := NoticeSecrets(ctx); len(told) != 0 {
		t.Fatal("told somebody who has one")
	}
}

// Every place that keeps a secret somebody gives asks MayKeepSecrets: a new
// caller of a secret store's Put asks it too, and is then added here.
func TestWhoKeepsSecrets(t *testing.T) {
	keep := []string{"config/services/configservice/impl/service.go", "connectors/connections/Secrets.go",
		"secrets/services/secretsservice/impl/Put.go", // Vault itself
		"secrets/vaultstore/Store.go", "secrets/Migrate.go"}
	root := ".."
	var found []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		stores := false // whether the file can hold a secret store at all
		for _, i := range f.Imports {
			p := strings.Trim(i.Path.Value, `"`)
			stores = stores || strings.HasSuffix(p, "features/config") || strings.HasSuffix(p, "features/secrets/vault")
		}
		rel, _ := filepath.Rel(root, path)
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !stores {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Put" || len(call.Args) != 3 {
				return true
			}
			on := ""
			switch x := sel.X.(type) {
			case *ast.Ident:
				on = x.Name
			case *ast.SelectorExpr:
				on = x.Sel.Name
			}
			// A secret store by its name, or anything given a SecretRef
			ref := false
			ast.Inspect(call.Args[1], func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && strings.Contains(strings.ToLower(id.Name), "ref") {
					ref = true
				}
				return true
			})
			if (ref || strings.Contains(strings.ToLower(on), "secret") || strings.Contains(rel, "secrets/")) && !slices.Contains(found, filepath.ToSlash(rel)) {
				found = append(found, filepath.ToSlash(rel))
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range found {
		if !slices.Contains(keep, f) {
			t.Errorf("%s keeps a secret: ask identity.MayKeepSecrets there, then name it here", f)
		}
	}
	for _, f := range keep {
		if !slices.Contains(found, f) {
			t.Errorf("%s is named here and keeps no secret any more", f)
		}
	}
}
