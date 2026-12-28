package ses

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/mailbulk"
)

// One account that sends for several businesses (forge 62c-3): each is an
// SES tenant, which sends only from the identities associated with it and
// has a reputation of its own, so SES stops one without the others.

// As is whom a send is for: an SES tenant, and tags of the messages, which
// come back with their events.
type As struct {
	Tenant string
	Tags   map[string]string
}

// ErrStopped says that SES has stopped a tenant's sending.
var ErrStopped = errors.New("SES has stopped the tenant's sending")

func stopped(e *apiError) bool {
	return e.Type == "MessageRejected" && strings.Contains(e.Message, "Sending disabled for")
}

// Account is what the account may do: outside the sandbox it may write to
// anybody.
func (x *Session) Account(ctx adapter.Context) (production bool, err error) {
	var out struct{ ProductionAccessEnabled bool }
	status, e, err := x.do(ctx, "GET", "/v2/email/account", nil, &out)
	if err == nil && e != nil {
		err = errorOf(status, e)
	}
	return out.ProductionAccessEnabled, err
}

// call sends a request whose error of type is no error.
func (x *Session) call(ctx adapter.Context, method, path string, in, out any, fine string) error {
	status, e, err := x.do(ctx, method, path, in, out)
	if err != nil || e == nil || e.Type == fine {
		return err
	}
	return errorOf(status, e)
}

// Identity gives a domain's state, false when the account does not have it.
func (x *Session) Identity(ctx adapter.Context, domain string) (mailbulk.Identity, bool, error) {
	id, err := x.identity(ctx, domain)
	return id, len(id.Records) > 0 || id.Verified, err
}

// AddIdentity adds a domain to the account, unless it is there, and gives
// the DNS records to publish. One whose records SES stopped looking for,
// after three days, is added anew.
func (x *Session) AddIdentity(ctx adapter.Context, domain string) (mailbulk.Identity, error) {
	id, ok, err := x.Identity(ctx, domain)
	if err == nil && ok && id.DKIM == "failed" && !id.Verified {
		err, ok = x.RemoveIdentity(ctx, domain), false
	}
	if err != nil || ok {
		return id, err
	}
	if err := x.call(ctx, "POST", "/v2/email/identities", map[string]any{"EmailIdentity": domain}, nil, "AlreadyExistsException"); err != nil {
		return id, err
	}
	return x.identity(ctx, domain)
}

// RemoveIdentity removes a domain from the account.
func (x *Session) RemoveIdentity(ctx adapter.Context, domain string) error {
	return x.call(ctx, "DELETE", "/v2/email/identities/"+url.PathEscape(domain), nil, nil, "NotFoundException")
}

type tenantInfo struct {
	TenantArn     string
	SendingStatus string
}

func (x *Session) tenant(ctx adapter.Context, name string) (tenantInfo, error) {
	var out struct{ Tenant tenantInfo }
	err := x.call(ctx, "POST", "/v2/email/tenants/get", map[string]any{"TenantName": name}, &out, "NotFoundException")
	return out.Tenant, err
}

// arnPrefix gives the account's ARN prefix, from one of a tenant's.
func arnPrefix(tenant string) (string, error) {
	i := strings.Index(tenant, ":tenant/")
	if i < 0 {
		return "", connectors.Errorf(connectors.CodeUnavailable, "SES gave no ARN for the tenant")
	}
	return tenant[:i+1], nil
}

// Associate lets a tenant, made when it is not there, send from a domain
// with the connection's configuration set.
func (x *Session) Associate(ctx adapter.Context, name, domain string) error {
	t, err := x.tenant(ctx, name)
	if err == nil && t.TenantArn == "" {
		if err = x.call(ctx, "POST", "/v2/email/tenants", map[string]any{"TenantName": name}, nil, "AlreadyExistsException"); err == nil {
			t, err = x.tenant(ctx, name)
		}
	}
	if err != nil {
		return err
	}
	arn, err := arnPrefix(t.TenantArn)
	if err != nil {
		return err
	}
	resources := []string{arn + "identity/" + domain}
	if x.st.ConfigurationSet != "" {
		resources = append(resources, arn+"configuration-set/"+x.st.ConfigurationSet)
	}
	for _, r := range resources {
		if err := x.call(ctx, "POST", "/v2/email/tenants/resources", map[string]any{"TenantName": name, "ResourceArn": r}, nil, "AlreadyExistsException"); err != nil {
			return err
		}
	}
	return nil
}

// Dissociate ends a tenant's use of a domain.
func (x *Session) Dissociate(ctx adapter.Context, name, domain string) error {
	t, err := x.tenant(ctx, name)
	if err != nil || t.TenantArn == "" {
		return err
	}
	arn, err := arnPrefix(t.TenantArn)
	if err != nil {
		return err
	}
	return x.call(ctx, "POST", "/v2/email/tenants/resources/delete", map[string]any{"TenantName": name, "ResourceArn": arn + "identity/" + domain}, nil, "NotFoundException")
}

// Reinstate has SES send for a tenant again after it stopped it. What SES's
// own people stopped, only they start again.
func (x *Session) Reinstate(ctx adapter.Context, name string) error {
	t, err := x.tenant(ctx, name)
	if err != nil || t.TenantArn == "" || t.SendingStatus == "ENABLED" {
		return err
	}
	return x.call(ctx, "PUT", "/v2/email/reputation/entities/RESOURCE/"+escape(t.TenantArn)+"/customer-managed-status", map[string]any{"SendingStatus": "REINSTATED"}, nil, "")
}

// SettingsOf reads a connection's settings.
func SettingsOf(raw json.RawMessage) (Settings, error) {
	return readSettings(adapter.Connection{Settings: raw})
}
