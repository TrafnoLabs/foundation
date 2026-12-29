package signup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// Report this page (forge 88k-5c): a stranger's workspace can show the world
// a page under Axiom's own address, so whoever meets a bad one can say so.

// ReportPath is where a page is reported; page is its path.
const ReportPath = "/report"

// ReportLink is the address that reports the page at path.
func ReportLink(path string) string { return ReportPath + "?page=" + url.QueryEscape(path) }

type reason struct{ ID, Label string }

var reasons = []reason{
	{"pretends", "It pretends to be somebody else, or asks for passwords or card numbers"},
	{"harm", "It is illegal or harmful"},
	{"spam", "It is spam, or I was sent here without asking"},
	{"other", "Something else"},
}

const (
	reportsBucket = "signup_reports"
	reportsADay   = 5  // of one visitor
	reportsOpen   = 20 // of one tenant, not looked at yet; more say nothing new
	keepReports   = 365 * 24 * time.Hour
)

var numbers = regexp.MustCompile(`[0-9]+`)

// reported finds the tenant whose page is at path: a public address names
// its tenant, alone or in its token.
func (d Deps) reported(ctx context.Context, path string) (uint64, error) {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || len(path) > 500 {
		return 0, nil
	}
	var ids []uint64
	for _, n := range numbers.FindAllString(path, 10) {
		if id, err := strconv.ParseUint(n, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	var is []uint64
	if err := d.DB.WithContext(ctx).Model(&identity.Tenant{}).Where("id IN ?", ids).Pluck("id", &is).Error; err != nil {
		return 0, err
	}
	for _, id := range ids {
		if slices.Contains(is, id) {
			return id, nil
		}
	}
	return 0, nil
}

func reportPage(v *visit) {
	page := v.c.Query("page")
	switch t, err := v.d.reported(v.ctx, page); {
	case err != nil:
		v.trouble(err)
	case t == 0:
		v.draw(http.StatusNotFound, view{Page: "reported", Title: "There is no such page", Lead: "The address is not one of a page here."})
	default:
		v.draw(http.StatusOK, view{Page: "report", Title: "Report a page", Lead: "The page was made by somebody who uses Axiom, not by Axiom. Tell us what is wrong with it, and we look at it.", Reported: page, Reasons: reasons})
	}
}

func report(v *visit) {
	page, kind, why := v.c.PostForm("page"), v.c.PostForm("kind"), clean(v.c.PostForm("why"), 1000)
	t, err := v.d.reported(v.ctx, page)
	if err != nil {
		v.trouble(err)
		return
	}
	if t == 0 || !slices.ContainsFunc(reasons, func(r reason) bool { return r.ID == kind }) {
		v.draw(http.StatusBadRequest, view{Page: "report", Title: "Report a page", Problem: "Choose what is wrong with it.", Reported: page, Reasons: reasons, Heard: why})
		return
	}
	thanks := view{Page: "reported", Title: "Thank you", Lead: "We look at the page. You will not hear from us, since we did not ask who you are."}
	if v.c.PostForm("website") != "" { // a field no person sees
		v.draw(http.StatusOK, thanks)
		return
	}
	switch ok, err := v.d.mayReport(v.ctx, rest.Visitor(v.c)); {
	case err != nil:
		v.trouble(err)
		return
	case !ok:
		v.draw(http.StatusTooManyRequests, view{Page: "reported", Title: "That is enough for today", Lead: "You reported several pages today. We look at them all; please come back tomorrow with more."})
		return
	}
	gdb := v.d.DB.WithContext(v.ctx)
	var open int64
	if err := gdb.Model(&identity.PageReport{}).Where("tenant_id = ? AND seen_at IS NULL", t).Count(&open).Error; err != nil {
		v.trouble(err)
		return
	}
	if open < reportsOpen {
		if err := gdb.Create(&identity.PageReport{TenantID: t, Page: page, Kind: kind, Why: why}).Error; err != nil {
			v.trouble(err)
			return
		}
		if open == 0 && v.d.Shop.Alarm != nil { // the rest are read together
			v.d.Shop.Alarm(v.ctx, "page-report:"+strconv.FormatUint(t, 10)+":"+v.d.now().Format("20060102"), "A public page was reported",
				"A visitor reported a page of "+v.d.nameOf(v.ctx, t)+". It is under Administration › Sign-ups, with what they say. If it is what they say it is, suspend the workspace in Administration › Tenants.")
		}
	}
	v.draw(http.StatusOK, thanks)
}

func (d Deps) mayReport(ctx context.Context, visitor string) (bool, error) {
	kv, err := guest.KV(ctx, d.Guest.JetStream, reportsBucket, "How many pages each visitor reported, by day, the visitor as a hash (forge 88k-5)", invitesKept)
	if err != nil {
		return false, err
	}
	sum := sha256.Sum256([]byte(visitor))
	return count(ctx, kv, hex.EncodeToString(sum[:16])+"."+d.now().Format("20060102"), reportsADay)
}

// nameOf is a tenant's name for those who run the server, who are not told
// that of a personal one.
func (d Deps) nameOf(ctx context.Context, tenant uint64) string {
	if n := identity.StaffTenantName(ctx, d.DB, tenant); n != "" {
		return n
	}
	return "a workspace"
}

// Report is a reported page, for whoever gives places.
type Report struct {
	ID       uint64    `json:"id,string"`
	TenantID uint64    `json:"tenantId,string"`
	Tenant   string    `json:"tenant"`
	Page     string    `json:"page"`
	Kind     string    `json:"kind"`
	Why      string    `json:"why"`
	At       time.Time `json:"at"`
}

func (d Deps) reports(ctx context.Context) ([]Report, error) {
	var rows []identity.PageReport
	if err := d.DB.WithContext(ctx).Where("seen_at IS NULL").Order("id DESC").Limit(100).Find(&rows).Error; err != nil {
		return nil, err
	}
	out, names := []Report{}, map[uint64]string{}
	for _, r := range rows {
		if _, ok := names[r.TenantID]; !ok {
			names[r.TenantID] = d.nameOf(ctx, r.TenantID)
		}
		kind := r.Kind
		if i := slices.IndexFunc(reasons, func(x reason) bool { return x.ID == r.Kind }); i >= 0 {
			kind = reasons[i].Label
		}
		out = append(out, Report{ID: r.ID, TenantID: r.TenantID, Tenant: names[r.TenantID], Page: r.Page, Kind: kind, Why: r.Why, At: r.CreatedAt})
	}
	return out, nil
}

// Seen takes a report off the list: somebody looked at the page.
func Seen(args features.ServiceArgs, d Deps, id uint64) error {
	if err := May(args); err != nil {
		return err
	}
	done := d.DB.WithContext(args.Context()).Model(&identity.PageReport{}).Where("id = ? AND seen_at IS NULL", id).Updates(map[string]any{"seen_at": d.now(), "seen_by": args.Principal.UserID})
	if done.Error != nil {
		return log.Wrap(done.Error)
	}
	if done.RowsAffected == 0 {
		return refuse("no_report", "there is no such report, or somebody looked at it already")
	}
	return nil
}

var errBusy = errors.New("too many at once; try again")
