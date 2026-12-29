package signup

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"errors"
	"html/template"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/decimal"
	"github.com/SgtFlame/foundation/backend/features/enrichment"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/text/storehtml"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

//go:embed templates/*.html
var templates embed.FS

var pages = template.Must(template.ParseFS(templates, "templates/*.html"))

const (
	// Path is where people sign up.
	Path = "/start"
	// PlanOnly is the page for a person's own plan with no bundle; no
	// application has the id.
	PlanOnly = "plan"
	cookie   = "axiom_signup"
	// Keep is how long a sign-up that came to nothing is kept.
	Keep = 7 * 24 * time.Hour
	// KeepYes is how long a person's yes to being charged is kept once their
	// workspace was deleted for good.
	KeepYes = 3 * 365 * 24 * time.Hour
	// KeepClaims is for how many months a card or mailbox that had its free
	// trial is remembered; the privacy policy says so too.
	KeepClaims = 24
	bodyLimit  = 16 << 10
)

// Deps are what signing up needs of the server.
type Deps struct {
	DB *gorm.DB
	// Guest sends and checks the emailed codes, the guests' own way, with
	// a purpose of its own.
	Guest    guest.Deps
	Places   Places
	Settings func(ctx context.Context) Settings
	// Offers are what is on sale.
	Offers func(ctx context.Context) (appcatalogservice.SignUpOffersResponse, error)
	// Waiting is how many people wait on the trial list: they come before
	// whoever arrives now.
	Waiting func(ctx context.Context) (int, error)
	// Listed says on the trial list what became of whoever is on it with
	// this address: offered or started.
	Listed func(ctx context.Context, email, status string)
	// Tell tells the seller's Go to market app how far somebody came; nil
	// where there is nobody to tell. An error is one that passes.
	Tell func(ctx context.Context, t Told) error
	// Person is how a user is named.
	Person func(ctx context.Context, user uint64) string
	// MX finds a domain's mail servers; nil checks an address's form alone.
	MX enrichment.MXResolver
	// Base is the server's public address.
	Base func() string
	Now  func() time.Time
	// Shop takes the card and makes the workspace.
	Shop Shop
	// PlanAlone lets a person have their own plan without a bundle.
	PlanAlone bool
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now().UTC()
	}
	return time.Now().UTC()
}

func (d Deps) codes() guest.Deps {
	g := d.Guest
	g.Purpose, g.Now = "signUp", d.Now
	return g
}

// Register adds the pages to router, the root router.
func Register(router gin.IRouter, deps func() Deps) {
	with := func(sells bool, do func(*visit)) gin.HandlerFunc {
		return func(c *gin.Context) {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, bodyLimit)
			d := deps()
			ctx := c.Request.Context()
			v := &visit{c: c, ctx: ctx, d: d, st: d.Settings(ctx)}
			if v.st.Stopped {
				v.st.Trials, v.st.Subscribe = "closed", false
			}
			if c.Request.Method == http.MethodPost {
				if err := c.Request.ParseForm(); err != nil {
					v.say(http.StatusBadRequest, "That did not work", "Go back and try again.")
					return
				}
			}
			if sells {
				if err := v.selling(); err != nil {
					v.trouble(err)
					return
				}
			}
			do(v)
		}
	}
	at := func(do func(*visit)) gin.HandlerFunc { return with(true, do) }
	router.GET(Path, at(list))
	router.GET(Path+"/:bundle", at(form))
	router.POST(Path+"/:bundle", at(ask))
	router.GET(Path+"/code", at(codePage))
	router.POST(Path+"/code", at(checkCode))
	router.POST(Path+"/again", at(again))
	router.GET(Path+"/pay", at(payPage))
	router.POST(Path+"/pay", at(pay))
	router.GET(Path+"/card", with(false, cardPage))
	router.POST(Path+"/elsewhere", with(false, elsewhere))
	router.GET(Path+"/back", with(false, back))
	router.POST(Path+"/back", with(false, back))
	router.GET(Path+"/done", with(false, donePage))
	router.GET(Path+"/trial/:token", with(false, trialPage))
	router.POST(Path+"/trial/:token", with(false, cancelTrial))
	router.GET(ReportPath, with(false, reportPage))
	router.POST(ReportPath, with(false, report))
	router.GET(Path+"/offer/:token", at(offerPage))
	router.POST(Path+"/offer/:token", at(takeOffer))
}

// visit is one request of somebody signing up.
type visit struct {
	c    *gin.Context
	ctx  context.Context
	d    Deps
	st   Settings
	sale appcatalogservice.SignUpOffersResponse
}

// view is what the pages draw.
type view struct {
	Page, Title, Lead, Problem string
	// The list
	Bundles []choice
	// The form
	Action, Campaign  string
	Source, Medium    string // with the campaign, from the link's utm tags
	Name, Email, Work string
	Heard             string
	News              bool
	FixedEmail        bool
	Trial, Ask        bool
	Every             string
	Prices            []price
	Pick              []choice // the bundles an offer lets them choose from
	Bundle            string
	Holds             []string
	Plan              string // what each person's plan adds
	Wrong             map[string]string
	Lines             []line // the summary
	First, Total      string
	List, Back, Held  string
	Reported          string // the page that is reported
	Reasons           []reason
	TrialDays         int
	Canceled          bool // the trial, on its own page
	HaveAnAcct        bool
	Alone             bool   // a personal tenant
	Agree, Charged    string // what they tick, and when the first charge is
	Terms, Privacy    string // the addresses of the terms and the privacy policy, "" while there are none
	Key, Secret       string // what opens Stripe's form
	Script            template.HTML
	Away              string // Stripe's own page
	Refresh           int    // seconds until the page is loaded again
}

type choice struct {
	ID, Name, About, Price string
	Holds                  []string
	Trial, Subscribe, On   bool
}

type price struct {
	Every, Label, Price string
	On                  bool
}

type line struct{ What, Price string }

func (v *visit) draw(status int, page view) {
	h := v.c.Writer.Header()
	policy, referrer := "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'", "no-referrer"
	if page.Key != "" { // Stripe's form asks where it is
		policy, referrer = storehtml.PayPolicy, "strict-origin-when-cross-origin"
	}
	h.Set("Content-Security-Policy", policy)
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", referrer)
	h.Set("X-Content-Type-Options", "nosniff")
	if page.Page != "list" {
		h.Set("X-Robots-Tag", "noindex")
	}
	h.Set("Content-Type", "text/html; charset=utf-8")
	v.c.Status(status)
	if err := pages.ExecuteTemplate(v.c.Writer, "start.html", page); err != nil {
		log.Error(v.ctx, log.Wrap(err), "cannot draw a sign-up page")
	}
}

func (v *visit) say(status int, title, text string) {
	v.draw(status, view{Page: "said", Title: title, Lead: text})
}

// trouble says nothing of what is wrong, which is in the log.
func (v *visit) trouble(err error) {
	log.Error(v.ctx, log.Wrap(err), "the sign-up page failed")
	v.say(http.StatusServiceUnavailable, "Something went wrong on our side", "Nothing was charged. Please try again in a few minutes.")
}

func (v *visit) to(where string) {
	v.c.Header("Cache-Control", "no-store")
	v.c.Redirect(http.StatusSeeOther, where)
}

// ways are how a bundle can be had now.
func (v *visit) ways(o appcatalogservice.SignUpOffer) (trial, subscribe bool) {
	return v.st.TrialsOpen() && slices.ContainsFunc(o.Items, func(it appcatalogservice.SaleItem) bool { return it.Trial }), v.st.Subscribe
}

func (v *visit) offer(app string) *appcatalogservice.SignUpOffer {
	i := slices.IndexFunc(v.sale.Offers, func(o appcatalogservice.SignUpOffer) bool { return o.App == app })
	if i < 0 {
		return nil
	}
	return &v.sale.Offers[i]
}

func (v *visit) amount(it appcatalogservice.SaleItem) string {
	return storehtml.Money(it.Rate, v.sale.Currency) + " a " + it.Interval
}

// plan is each person's own plan, charged beside a bundle: billed as often
// as the bundle when it can be.
func (v *visit) plan(every string) *appcatalogservice.SaleItem {
	for i := range v.sale.Plans {
		if v.sale.Plans[i].Interval == every {
			return &v.sale.Plans[i]
		}
	}
	if len(v.sale.Plans) > 0 {
		return &v.sale.Plans[0]
	}
	return nil
}

// list is /start: what there is.
func list(v *visit) {
	campaign, source, medium := came(v.c.Query)
	page := view{Page: "list", Title: "Start with Axiom", Lead: "Choose what you want to do first. You can add the rest later.", Campaign: campaign, Source: source, Medium: medium}
	for _, o := range v.sale.Offers {
		trial, subscribe := v.ways(o)
		if trial || subscribe {
			page.Bundles = append(page.Bundles, choice{ID: o.App, Name: o.Name, About: o.Description, Holds: o.Holds, Price: v.amount(o.Items[0]), Trial: trial, Subscribe: subscribe})
		}
	}
	if len(v.sale.Plans) > 0 {
		p := v.sale.Plans[0]
		page.Plan = v.amount(p)
		if v.alone() {
			page.Bundles = append(page.Bundles, choice{ID: PlanOnly, Name: p.Name, About: "A workspace that is yours alone, without a bundle.", Price: v.amount(p), Subscribe: true})
		}
	}
	if len(page.Bundles) == 0 {
		v.closed("", campaign)
		return
	}
	v.draw(http.StatusOK, page)
}

// closed is the page while nothing can be started.
func (v *visit) closed(bundle, campaign string) {
	page := view{Page: "full", Title: "Axiom is not open to everybody yet", Lead: "Please come back in a few weeks.", List: v.listed(bundle, "", "", campaign)}
	if page.List != "" {
		page.Lead = "Leave your name on the list and we will write to you when there is a place."
	}
	v.draw(http.StatusOK, page)
}

// listed is the trial list's form with what is known filled in, or empty
// when the server has none.
func (v *visit) listed(bundle, name, email, campaign string) string {
	u, err := url.Parse(v.st.List)
	if err != nil || v.st.List == "" || u.Scheme != "https" && u.Scheme != "http" && !strings.HasPrefix(v.st.List, "/") {
		return ""
	}
	q := u.Query()
	for k, x := range map[string]string{"bundle": bundle, "name": name, "email": email, "from": campaign} {
		if x != "" {
			q.Set(k, x)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// full is the page of somebody who found no place.
func (v *visit) full(o identity.SignUp) {
	page := view{Page: "full", Title: "Every trial place is taken", List: v.listed(o.App, o.Name, o.Email, o.Campaign)}
	page.Lead = "Please come back in a few days."
	if page.List != "" {
		page.Lead = "Join the list, and we will write to you when it is your turn. Nothing was charged."
	}
	if v.st.Subscribe {
		page.Back = Path + "/" + url.PathEscape(o.App) + "?plan=subscribe"
	}
	v.draw(http.StatusOK, page)
}

// free is how many places there are for whoever comes now: none while
// others wait.
func (v *visit) free() (int, error) {
	if !v.st.TrialsOpen() || v.st.Places < 1 {
		return 0, nil
	}
	if v.d.Waiting != nil {
		n, err := v.d.Waiting(v.ctx)
		if err != nil || n > 0 {
			return 0, err
		}
	}
	return v.st.Places, nil
}

// form is /start/<bundle>: who they are.
func form(v *visit) {
	app := v.c.Param("bundle")
	campaign, source, medium := came(v.c.Query)
	s := identity.SignUp{App: app, Campaign: campaign, Source: source, Medium: medium, Trial: v.c.Query("plan") != "subscribe"}
	if !v.can(&s) {
		return
	}
	page := v.filled(s, v.c.Query("every"), nil)
	if s.Trial {
		free, err := v.free()
		if err != nil {
			v.trouble(err)
			return
		}
		all, err := v.d.Places.All(v.ctx)
		if err != nil {
			v.trouble(err)
			return
		}
		if len(all) >= free && v.c.Query("offered") == "" {
			page = view{Page: "full", Title: "Every trial place is taken", Lead: "Join the list, and we will write to you when it is your turn.", List: v.listed(app, "", "", campaign),
				Held: Path + "/" + url.PathEscape(app) + "?plan=trial&offered=1"}
			if v.st.Subscribe {
				page.Back = Path + "/" + url.PathEscape(app) + "?plan=subscribe"
			}
			if page.List == "" {
				page.Lead = "Please come back in a few days."
			}
		}
	}
	v.draw(http.StatusOK, page)
}

// alone tells whether somebody can have their own plan without a bundle: it
// comes with a personal tenant.
func (v *visit) alone() bool {
	return v.st.Subscribe && v.d.PlanAlone && identity.PersonalOn(v.ctx)
}

// can reports whether what is asked for can be had, and says so when not. A
// way that is closed gives way to the one that is open.
func (v *visit) can(s *identity.SignUp) bool {
	if s.App == PlanOnly {
		s.Trial = false
		if len(v.sale.Plans) > 0 && v.alone() {
			return true
		}
		v.closed("", s.Campaign)
		return false
	}
	o := v.offer(s.App)
	if o == nil {
		if len(v.sale.Offers) == 0 {
			v.closed("", s.Campaign)
			return false
		}
		v.to(Path)
		return false
	}
	trial, subscribe := v.ways(*o)
	switch {
	case !trial && !subscribe:
		v.closed(s.App, s.Campaign)
		return false
	case s.Trial && !trial:
		s.Trial = false
	case !s.Trial && !subscribe:
		s.Trial = true
	}
	return true
}

// items are how s can be paid for: a trial's only those that have one.
func (v *visit) items(s identity.SignUp) []appcatalogservice.SaleItem {
	if s.App == PlanOnly {
		return v.sale.Plans
	}
	o := v.offer(s.App)
	if o == nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(o.Items), func(it appcatalogservice.SaleItem) bool { return s.Trial && !it.Trial })
}

// filled is the form with what is known.
func (v *visit) filled(s identity.SignUp, every string, wrong map[string]string) view {
	way := "subscribe"
	if s.Trial {
		way = "trial"
	}
	page := view{Page: "form", Ask: true, Action: Path + "/" + url.PathEscape(s.App) + "?plan=" + way, Campaign: s.Campaign, Source: s.Source, Medium: s.Medium, Name: s.Name, Email: s.Email, Work: s.Workspace, Heard: s.Heard, News: s.News,
		Trial: s.Trial, TrialDays: v.st.TrialDays, Wrong: wrong, Bundle: s.App}
	name := ""
	if s.App == PlanOnly {
		name, page.Alone = v.sale.Plans[0].Name, true
	} else if o := v.offer(s.App); o != nil {
		name, page.Lead, page.Holds = o.Name, o.Description, o.Holds
		if p := v.plan("month"); p != nil {
			page.Plan = v.amount(*p)
		}
	}
	page.Title = "Subscribe to " + name
	if s.Trial {
		page.Title = name + ", free for " + strconv.Itoa(v.st.TrialDays) + " days"
	}
	page.Prices = v.prices(v.items(s), every)
	return page
}

// prices are the first item for a month and for a year.
func (v *visit) prices(items []appcatalogservice.SaleItem, every string) []price {
	out := []price{}
	for _, it := range items {
		if slices.ContainsFunc(out, func(p price) bool { return p.Every == it.Interval }) {
			continue
		}
		label := "Pay by the month"
		if it.Interval == "year" {
			label = "Pay by the year"
		}
		out = append(out, price{Every: it.Interval, Label: label, Price: v.amount(it), On: it.Interval == every})
	}
	if len(out) > 0 && !slices.ContainsFunc(out, func(p price) bool { return p.On }) {
		out[0].On = true
	}
	return out
}

// clean is one line of what somebody typed, at most so long.
func clean(s string, most int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return ' '
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > most {
		s = strings.TrimSpace(string(r[:most]))
	}
	return s
}

// typed reads the form into s, and what is wrong with it.
func (v *visit) typed(s *identity.SignUp) (string, map[string]string) {
	f := v.c.Request.PostForm
	s.Name, s.Workspace = clean(f.Get("name"), 80), clean(f.Get("workspace"), 80)
	s.Campaign, s.Source, s.Medium = came(f.Get)
	s.Heard, s.News, s.Seller = clean(f.Get("heard"), 300), f.Get("news") == "yes", v.sale.Seller
	wrong := map[string]string{}
	if s.Name == "" {
		wrong["name"] = "Say what we should call you."
	}
	if s.App == PlanOnly { // theirs alone, and nobody is told what it is called
		s.Workspace = ""
	} else if s.Workspace == "" {
		wrong["workspace"] = "Give your workspace a name, such as your business's. You can change it later."
	}
	every := f.Get("every")
	items := v.items(*s)
	i := slices.IndexFunc(items, func(it appcatalogservice.SaleItem) bool { return it.Interval == every })
	if i < 0 && len(items) > 0 {
		i = 0
	}
	if i >= 0 {
		if every = items[i].Interval; s.App == PlanOnly {
			s.PlanItem = items[i].Item
		} else {
			s.Item = items[i].Item
			if p := v.plan(every); p != nil {
				s.PlanItem = p.Item
			}
		}
	}
	return every, wrong
}

// ask takes the form, keeps the sign-up and mails a code. What it answers
// is the same whether or not the address has an account.
func ask(v *visit) {
	f := v.c.Request.PostForm
	s := identity.SignUp{App: v.c.Param("bundle"), Trial: v.c.Param("bundle") != PlanOnly && v.c.Query("plan") != "subscribe", State: identity.SignUpAsked}
	s.Campaign, s.Source, s.Medium = came(f.Get)
	want := s.Trial
	if !v.can(&s) {
		return
	}
	every, wrong := v.typed(&s)
	s.Email = strings.ToLower(strings.TrimSpace(f.Get("email")))
	if _, ok := enrichment.Syntax(s.Email); !ok {
		wrong["email"] = "Give an email address we can write to."
	} else if v.d.MX != nil {
		ctx, cancel := context.WithTimeout(v.ctx, 3*time.Second)
		check := enrichment.VerifyEmail(ctx, v.d.MX, s.Email)
		cancel()
		switch check.Status {
		case enrichment.Invalid:
			wrong["email"] = "Mail cannot reach this address: " + check.Reason + "."
		case enrichment.Disposable:
			wrong["email"] = "Use an address you keep: we write to it before anything is charged."
		}
	}
	if s.Trial != want { // what they pressed is closed meanwhile: they see so first
		wrong["way"] = "This has changed since you opened the page. Look at it again."
	}
	if len(wrong) > 0 {
		v.draw(http.StatusUnprocessableEntity, v.filled(s, every, wrong))
		return
	}
	if f.Get("website") != "" { // no person sees that field
		v.to(Path + "/code")
		return
	}
	s.EmailKey = Mailbox(s.Email)
	if fail := v.mail(s.Email); fail != nil {
		v.draw(fail.Status, v.filled(s, every, map[string]string{"email": sentence(fail.Message)}))
		return
	}
	v.begin(s, "/code")
}

func sentence(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + strings.TrimSuffix(s[n:], ".") + "."
}

func (v *visit) mail(email string) *guest.Failure {
	return guest.IssueCode(v.ctx, v.d.codes(), guest.ClientIP(v.c), email, func(n string) *guest.Message {
		return &guest.Message{To: email, Subject: n + " is your code for Axiom",
			Body: "Your code to go on signing up for Axiom is " + n + ".\n\nIt works for ten minutes. If you did not ask for it, you can ignore this email: nothing happens without it."}
	})
}

// begin keeps a sign-up and goes on with it in this browser.
func (v *visit) begin(s identity.SignUp, next string) {
	if err := v.d.DB.WithContext(v.ctx).Create(&s).Error; err != nil {
		v.trouble(err)
		return
	}
	k, err := guest.Key(v.ctx, v.d.Guest.JetStream)
	if err != nil {
		v.trouble(err)
		return
	}
	id := strconv.FormatUint(s.ID, 10)
	http.SetCookie(v.c.Writer, &http.Cookie{Name: cookie, Value: id + "." + sign(k, "sign-up", id), Path: Path, MaxAge: int(Keep.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(v.d.Base(), "https:")})
	v.to(Path + next)
}

func sign(k []byte, parts ...string) string {
	m := hmac.New(sha256.New, k)
	m.Write([]byte("signup|" + strings.Join(parts, "|")))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// mine is the sign-up this browser is in, or nil when it has none, which
// is then told.
func (v *visit) mine() *identity.SignUp {
	raw, _ := v.c.Cookie(cookie)
	id, mac, ok := strings.Cut(raw, ".")
	n, err := strconv.ParseUint(id, 10, 64)
	if ok && err == nil {
		k, err := guest.Key(v.ctx, v.d.Guest.JetStream)
		if err != nil {
			v.trouble(err)
			return nil
		}
		if hmac.Equal([]byte(mac), []byte(sign(k, "sign-up", id))) {
			var s identity.SignUp
			if err := v.d.DB.WithContext(v.ctx).Where("id = ?", n).Limit(1).Find(&s).Error; err != nil {
				v.trouble(err)
				return nil
			}
			if s.ID != 0 {
				return &s
			}
		}
	}
	v.say(http.StatusNotFound, "Start again", "This browser has no sign-up under way. It may have been too long, or begun in another browser.")
	return nil
}

func codePage(v *visit) {
	s := v.mine()
	switch {
	case s == nil:
	case s.State != identity.SignUpAsked:
		v.to(Path + "/pay")
	default:
		v.askCode(http.StatusOK, s, "")
	}
}

func (v *visit) askCode(status int, s *identity.SignUp, problem string) {
	page := view{Page: "code", Title: "Check your email", Email: s.Email, Problem: problem, Back: Path + "/" + url.PathEscape(s.App)}
	if v.c.Query("again") != "" && problem == "" {
		page.Lead = "Another code is on its way. Only the latest one works."
	}
	v.draw(status, page)
}

// checkCode takes the code: the address is theirs.
func checkCode(v *visit) {
	s := v.mine()
	if s == nil {
		return
	}
	if s.State != identity.SignUpAsked {
		v.to(Path + "/pay")
		return
	}
	if fail := guest.CheckCode(v.ctx, v.d.codes(), s.Email, v.c.Request.PostForm.Get("code")); fail != nil {
		v.askCode(fail.Status, s, sentence(fail.Message))
		return
	}
	at := v.d.now()
	if err := v.d.DB.WithContext(v.ctx).Model(&identity.SignUp{}).Where("id = ? AND state = ?", s.ID, identity.SignUpAsked).
		Updates(map[string]any{"state": identity.SignUpProved, "proved_at": at}).Error; err != nil {
		v.trouble(err)
		return
	}
	v.to(Path + "/pay")
}

func again(v *visit) {
	s := v.mine()
	switch {
	case s == nil:
	case s.State != identity.SignUpAsked:
		v.to(Path + "/pay")
	default:
		if fail := v.mail(s.Email); fail != nil {
			v.askCode(fail.Status, s, sentence(fail.Message))
			return
		}
		v.to(Path + "/code?again=1")
	}
}

// accounts is how many accounts have the address, which only its owner is
// told.
func (v *visit) accounts(email string) (n int64, err error) {
	err = v.d.DB.WithContext(v.ctx).Model(&identity.User{}).Where("LOWER(email) = ? AND disabled = ?", email, false).Count(&n).Error
	return n, err
}

// chosen are the items a sign-up pays for as they are sold now, the
// bundle's and the person's plan; nil when they no longer are.
func (v *visit) chosen(s identity.SignUp) (items, plan []appcatalogservice.SaleItem) {
	by := func(list []appcatalogservice.SaleItem, id string) []appcatalogservice.SaleItem {
		if i := slices.IndexFunc(list, func(it appcatalogservice.SaleItem) bool { return it.Item == id }); i >= 0 {
			return []appcatalogservice.SaleItem{list[i]}
		}
		return nil
	}
	plan = by(v.sale.Plans, s.PlanItem)
	if s.App == PlanOnly {
		return plan, nil
	}
	if s.PlanItem != "" && plan == nil {
		return nil, nil
	}
	return by(v.items(s), s.Item), plan
}

// total is what is charged each time, when everything is charged as often.
func (v *visit) total(items []appcatalogservice.SaleItem) string {
	if len(items) < 2 {
		return ""
	}
	sum := new(big.Rat)
	for _, it := range items {
		n, err := decimal.Parse(it.Rate)
		if err != nil || it.Interval != items[0].Interval {
			return ""
		}
		sum.Add(sum, n)
	}
	return storehtml.Money(decimal.String(sum, 2), v.sale.Currency) + " a " + items[0].Interval
}

// OfferLink is where whoever was offered a place takes it. The link is
// only ever mailed to them, so opening it proves the address.
func (d Deps) OfferLink(ctx context.Context, p Place) (string, error) {
	k, err := guest.Key(ctx, d.Guest.JetStream)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(d.Base(), "/") + Path + "/offer/" + p.ID + "." + sign(k, "offer", p.ID, Mailbox(p.Email)), nil
}

// offered is the place of the offer this link is for, or nil, which is
// then told.
func (v *visit) offered() *Place {
	if v.st.Stopped {
		v.closed("", "")
		return nil
	}
	id, mac, _ := strings.Cut(v.c.Param("token"), ".")
	p, ok, err := v.d.Places.Offered(v.ctx, id)
	if err != nil {
		v.trouble(err)
		return nil
	}
	if ok {
		k, err := guest.Key(v.ctx, v.d.Guest.JetStream)
		if err != nil {
			v.trouble(err)
			return nil
		}
		if hmac.Equal([]byte(mac), []byte(sign(k, "offer", id, Mailbox(p.Email)))) {
			return &p
		}
	}
	v.draw(http.StatusNotFound, view{Page: "full", Title: "This link does not work any more", Lead: "A place is kept for a few days, and works once. If you still want it, answer the email it came in.", List: v.listed("", "", "", "")})
	return nil
}

// trials are the bundles a place can be used for: the one it was given
// for, while it has a trial, else any.
func (v *visit) trials(p Place) []appcatalogservice.SignUpOffer {
	all := slices.DeleteFunc(slices.Clone(v.sale.Offers), func(o appcatalogservice.SignUpOffer) bool {
		return !slices.ContainsFunc(o.Items, func(it appcatalogservice.SaleItem) bool { return it.Trial })
	})
	if i := slices.IndexFunc(all, func(o appcatalogservice.SignUpOffer) bool { return o.App == p.Bundle }); i >= 0 {
		return all[i : i+1]
	}
	return all
}

func offerPage(v *visit) {
	if p := v.offered(); p != nil {
		v.showOffer(http.StatusOK, *p, identity.SignUp{Name: p.Name}, "", nil)
	}
}

func (v *visit) showOffer(status int, p Place, s identity.SignUp, every string, wrong map[string]string) {
	trials := v.trials(p)
	if len(trials) == 0 {
		v.trouble(errors.New("a place was offered, and no bundle has a trial"))
		return
	}
	if !slices.ContainsFunc(trials, func(o appcatalogservice.SignUpOffer) bool { return o.App == s.App }) {
		s.App = trials[0].App
	}
	s.Email, s.Trial = p.Email, true
	page := v.filled(s, every, wrong)
	page.Action, page.FixedEmail = v.c.Request.URL.Path, true
	if len(trials) > 1 {
		page.Title, page.Lead, page.Holds, page.Plan = "Your free trial of Axiom", "A place is kept for you until "+p.end().Format("January 2")+". Choose what to try.", nil, ""
		for _, o := range trials {
			page.Pick = append(page.Pick, choice{ID: o.App, Name: o.Name, About: o.Description, Price: v.amount(o.Items[0]), On: o.App == s.App})
		}
		page.Prices = []price{{Every: "month", Label: "Pay by the month after the trial"}, {Every: "year", Label: "Pay by the year after the trial"}}
		page.Prices[0].On, page.Prices[1].On = every != "year", every == "year"
	}
	v.draw(status, page)
}

// end is until when an offered place is kept.
func (p Place) end() time.Time {
	if !p.OfferUntil.IsZero() {
		return p.OfferUntil
	}
	return p.Until
}

func takeOffer(v *visit) {
	p := v.offered()
	if p == nil {
		return
	}
	at := v.d.now()
	s := identity.SignUp{App: v.c.Request.PostForm.Get("bundle"), Trial: true, State: identity.SignUpProved, ProvedAt: &at, Offer: p.ID, Email: p.Email, EmailKey: Mailbox(p.Email)}
	trials := v.trials(*p)
	if len(trials) == 1 {
		s.App = trials[0].App
	}
	every, wrong := v.typed(&s)
	if s.Item == "" || !slices.ContainsFunc(trials, func(o appcatalogservice.SignUpOffer) bool { return o.App == s.App }) {
		wrong["bundle"] = "Choose what to try."
	}
	if len(wrong) > 0 {
		v.showOffer(http.StatusUnprocessableEntity, *p, s, every, wrong)
		return
	}
	v.begin(s, "/pay")
}

// Purge deletes the sign-ups that came to nothing, and those whose workspace
// was deleted for good long ago; of one deleted lately only the yes to being
// charged is kept, with who gave it. A card or mailbox that had its trial is
// forgotten after KeepClaims months, and may have another.
func Purge(ctx context.Context, d Deps) error {
	if err := d.DB.WithContext(ctx).Where("created_at < ?", d.now().AddDate(0, -KeepClaims, 0)).Delete(&identity.SignUpClaim{}).Error; err != nil {
		return err
	}
	if err := d.DB.WithContext(ctx).Where("seen_at < ?", d.now().Add(-keepReports)).Delete(&identity.PageReport{}).Error; err != nil {
		return err
	}
	gone := func(q *gorm.DB) *gorm.DB {
		return q.Model(&identity.Removal{}).Select("subject").Where("kind = ? AND state = ?", identity.RemovalTenant, identity.RemovalDone)
	}
	gdb := d.DB.WithContext(ctx)
	if err := gdb.Where("tenant_id = 0 AND state IN ? AND updated_at < ?", []string{identity.SignUpAsked, identity.SignUpProved, identity.SignUpRefused, identity.SignUpUndone}, d.now().Add(-Keep)).Delete(&identity.SignUp{}).Error; err != nil {
		return err
	}
	if err := gdb.Where("tenant_id <> 0 AND tenant_id IN (?)", gone(gdb).Where("state_at < ?", d.now().Add(-KeepYes))).Delete(&identity.SignUp{}).Error; err != nil {
		return err
	}
	return gdb.Model(&identity.SignUp{}).Where("tenant_id <> 0 AND workspace <> '' AND tenant_id IN (?)", gone(gdb)).UpdateColumn("workspace", "").Error
}

// came is where somebody came from: the campaign, named by from or
// utm_campaign, with the site and the kind of link.
func came(get func(string) string) (campaign, source, medium string) {
	return clean(cmp.Or(get("utm_campaign"), get("from")), 100), clean(get("utm_source"), 100), clean(get("utm_medium"), 100)
}
