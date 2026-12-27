package landinghtml

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
)

// Render draws a page. It never fails: what it cannot draw (an unknown
// section, an address it may not hold, a form from elsewhere) is left out
// with a problem, so a preview always shows what the public page would.
func Render(p Page, o Options) Result {
	r := &renderer{theme: themeOf(p.Theme), opts: o}
	secs := p.Sections
	if len(secs) > MaxSections {
		r.problem("sections", fmt.Sprintf("a page holds at most %d sections; the rest are left out", MaxSections))
		secs = secs[:MaxSections]
	}
	var body strings.Builder
	alt := false
	for i, s := range secs {
		path := fmt.Sprintf("sections[%d]", i)
		h, ok := r.section(s, path, alt)
		if !ok {
			continue
		}
		body.WriteString(h)
		if s.Type != Hero && s.Type != Footer {
			alt = !alt
		}
	}
	title := strings.TrimSpace(p.Title)
	if title == "" {
		title = "Untitled page"
		r.problem("title", "the page needs a title")
	}
	var sb strings.Builder
	sb.WriteString("<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\" />\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\" />\n")
	fmt.Fprintf(&sb, "<title>%s</title>\n", esc(clip(title, 200)))
	if d := strings.TrimSpace(p.Description); d != "" {
		fmt.Fprintf(&sb, "<meta name=\"description\" content=\"%s\" />\n", esc(clip(d, 400)))
		fmt.Fprintf(&sb, "<meta property=\"og:description\" content=\"%s\" />\n", esc(clip(d, 400)))
	}
	fmt.Fprintf(&sb, "<meta property=\"og:title\" content=\"%s\" />\n", esc(clip(title, 200)))
	if o.NoIndex {
		sb.WriteString("<meta name=\"robots\" content=\"noindex\" />\n")
	}
	if c, ok := r.addr(o.Canonical, "", false); ok && o.Canonical != "" {
		fmt.Fprintf(&sb, "<link rel=\"canonical\" href=\"%s\" />\n", c)
	}
	sb.WriteString("<style>")
	sb.WriteString(r.css())
	if strings.Contains(body.String(), `class="shelf"`) || o.Frame.Body != "" {
		sb.WriteString(shelfCSS)
	}
	sb.WriteString(o.Frame.CSS)
	sb.WriteString("</style>\n")
	sb.WriteString(o.Frame.Head)
	if s, ok := r.addr(o.Script, "", false); ok && o.Script != "" {
		nonce := ""
		if n := strings.TrimSpace(o.Nonce); n != "" && nonceRE.MatchString(n) {
			nonce = ` nonce="` + n + `"`
		}
		fmt.Fprintf(&sb, "<script async src=\"%s\"%s></script>\n", s, nonce)
	}
	sb.WriteString("</head>\n<body>\n" + o.Frame.Header + "<main>\n")
	sb.WriteString(o.Frame.Body)
	sb.WriteString(body.String())
	sb.WriteString("</main>\n" + o.Frame.Footer + "</body>\n</html>\n")
	if r.problems == nil {
		r.problems = []Problem{}
	}
	if r.forms == nil {
		r.forms = []string{}
	}
	return Result{HTML: sb.String(), Text: strings.TrimSpace(strings.Join(r.text, "\n\n")), Links: r.links, Forms: r.forms, Problems: r.problems}
}

type renderer struct {
	theme    Theme
	opts     Options
	problems []Problem
	text     []string
	links    int
	forms    []string
	body     bool // drawing a page's own body, whose headings are under its h1
}

// under is the heading a person's text uses: one level higher in a page's
// body than in a section, which has a heading of its own.
func (r *renderer) under(tag string) string {
	if !r.body {
		return tag
	}
	return map[string]string{"h3": "h2", "h4": "h3"}[tag]
}

func (r *renderer) problem(path, msg string) {
	r.problems = append(r.problems, Problem{Path: path, Message: msg})
}

func (r *renderer) say(parts ...string) {
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			r.text = append(r.text, p)
		}
	}
}

var idRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,40}$`)
var nonceRE = regexp.MustCompile(`^[A-Za-z0-9+/=_-]{8,64}$`)

func (r *renderer) open(s Section, class string, alt bool) string {
	id := ""
	if idRE.MatchString(s.ID) {
		id = ` id="` + s.ID + `"`
	}
	if alt {
		class += " alt"
	}
	return fmt.Sprintf(`<section class="%s"%s><div class="wrap">`, class, id)
}

const closeSec = "</div></section>\n"

func (r *renderer) heading(tag, s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	r.say(plainInline(s))
	return fmt.Sprintf("<%s>%s</%s>", tag, r.inline(clip(s, 300), ""), tag)
}

func (r *renderer) section(s Section, path string, alt bool) (string, bool) {
	if WithItems[s.Type] && len(s.Items) > MaxItems {
		r.problem(path+".items", fmt.Sprintf("a section holds at most %d items; the rest are left out", MaxItems))
		s.Items = s.Items[:MaxItems]
	}
	if len(s.Text) > MaxText {
		r.problem(path+".text", "the text is too long and was cut")
		s.Text = clip(s.Text, MaxText)
	}
	align := alignOf(s.Align, "left")
	var b strings.Builder
	switch s.Type {
	case Hero:
		align = alignOf(s.Align, "center")
		b.WriteString(r.open(s, "hero a-"+align, false))
		b.WriteString(`<div class="hero-copy">`)
		if s.Title == "" {
			r.problem(path+".title", "a hero needs a title")
		}
		b.WriteString(r.heading("h1", s.Title))
		b.WriteString(r.prose(s.Text, path+".text", "lead"))
		btns := r.button(s.Label, s.Href, path+".href", "btn") + r.button(s.Label2, s.Href2, path+".href2", "btn ghost")
		if btns != "" {
			b.WriteString(`<p class="actions">` + btns + `</p>`)
		}
		b.WriteString(`</div>`)
		if s.Image != "" {
			if src, ok := r.addr(s.Image, path+".image", false); ok {
				fmt.Fprintf(&b, `<img class="hero-img" src="%s" alt="%s" />`, src, esc(s.Alt))
			}
		}
		b.WriteString(closeSec)
	case Benefits, Testimonials, FAQ, Pricing:
		b.WriteString(r.open(s, s.Type, alt))
		b.WriteString(r.heading("h2", s.Title))
		b.WriteString(r.prose(s.Text, path+".text", "intro"))
		if len(s.Items) == 0 {
			r.problem(path+".items", "add at least one item")
		}
		if s.Type == FAQ {
			b.WriteString(`<div class="faq-list">`)
		} else {
			b.WriteString(`<div class="grid">`)
		}
		for j, it := range s.Items {
			b.WriteString(r.item(s.Type, it, fmt.Sprintf("%s.items[%d]", path, j)))
		}
		b.WriteString(`</div>`)
		b.WriteString(closeSec)
	case Form:
		b.WriteString(r.open(s, "form", alt))
		b.WriteString(r.heading("h2", s.Title))
		b.WriteString(r.prose(s.Text, path+".text", "intro"))
		if u, ok := r.form(s.Href, path+".href"); ok {
			fmt.Fprintf(&b, `<iframe class="form-frame" src="%s" title="%s" loading="lazy"></iframe>`, u, esc(firstNonEmpty(s.Title, "Form")))
		}
		b.WriteString(closeSec)
	case CTA:
		align = alignOf(s.Align, "center")
		b.WriteString(r.open(s, "cta a-"+align, alt))
		b.WriteString(r.heading("h2", s.Title))
		b.WriteString(r.prose(s.Text, path+".text", "lead"))
		if btn := r.button(s.Label, s.Href, path+".href", "btn"); btn != "" {
			b.WriteString(`<p class="actions">` + btn + `</p>`)
		} else if s.Label == "" {
			r.problem(path+".label", "a call to action needs a button")
		}
		b.WriteString(closeSec)
	case Join:
		align = alignOf(s.Align, "center")
		b.WriteString(r.open(s, "cta join a-"+align, alt))
		b.WriteString(r.heading("h2", s.Title))
		b.WriteString(r.prose(s.Text, path+".text", "lead"))
		if btn := r.join(s, path); btn != "" {
			b.WriteString(`<p class="actions">` + btn + `</p>`)
		}
		b.WriteString(closeSec)
	case Products, Collection:
		shelf, ok := r.goods(s, path)
		if !ok {
			return "", false
		}
		b.WriteString(r.open(s, s.Type, alt))
		title, level := firstNonEmpty(s.Title, shelf.Title), 3
		if strings.TrimSpace(title) == "" {
			level = 2 // under the page's own heading
		}
		b.WriteString(r.heading("h2", title))
		b.WriteString(r.prose(s.Text, path+".text", "intro"))
		b.WriteString(Cards(shelf.Cards, level))
		for _, c := range shelf.Cards {
			r.say(c.Title + " " + c.Price)
		}
		r.links += len(shelf.Cards)
		if shelf.Href != "" {
			r.links++
			fmt.Fprintf(&b, `<p class="actions"><a class="btn ghost" href="%s">See them all</a></p>`, esc(shelf.Href))
		}
		b.WriteString(closeSec)
	case Text:
		b.WriteString(r.open(s, "text a-"+align, alt))
		b.WriteString(r.heading("h2", s.Title))
		b.WriteString(r.prose(s.Text, path+".text", ""))
		b.WriteString(closeSec)
	case Image:
		src, ok := r.addr(s.Image, path+".image", false)
		if !ok {
			return "", false
		}
		b.WriteString(r.open(s, "image", alt))
		fmt.Fprintf(&b, `<figure><img src="%s" alt="%s" />`, src, esc(s.Alt))
		if c := strings.TrimSpace(s.Text); c != "" {
			r.say(plainInline(c))
			fmt.Fprintf(&b, `<figcaption>%s</figcaption>`, r.inline(clip(c, 400), path+".text"))
		}
		b.WriteString(`</figure>`)
		b.WriteString(closeSec)
	case Footer:
		b.WriteString(`<footer class="footer"><div class="wrap">`)
		b.WriteString(r.prose(s.Text, path+".text", "small"))
		b.WriteString(`</div></footer>` + "\n")
	default:
		r.problem(path+".type", fmt.Sprintf("%q is not a section type: use one of %s", clip(s.Type, 40), strings.Join(Types, ", ")))
		return "", false
	}
	return b.String(), true
}

// goods is a products or collection section's shelf; one with nothing on it
// is left out, and named when it is the design's fault.
func (r *renderer) goods(s Section, path string) (Shelf, bool) {
	if r.opts.Goods == nil {
		r.problem(path+".type", "the shop is not open, so there is nothing to show from it")
		return Shelf{}, false
	}
	if s.Type == Collection && strings.TrimSpace(s.Collection) == "" {
		r.problem(path+".collection", "choose the collection to show")
		return Shelf{}, false
	}
	shelf, ok := r.opts.Goods(s)
	switch {
	case !ok && s.Type == Collection:
		r.problem(path+".collection", "the collection it shows is no longer in the shop: choose another")
	case !ok:
		r.problem(path+".products", "the products it shows are no longer in the shop: choose others")
	}
	return shelf, ok && len(shelf.Cards) > 0
}

// Cards draws products as a grid of links. h is the level of their
// headings, one under the section's.
func Cards(cards []Card, h int) string {
	var b strings.Builder
	b.WriteString(`<ul class="shelf">`)
	for _, c := range cards {
		b.WriteString(`<li><a class="good" href="` + esc(c.Href) + `"><span class="shot">`)
		if c.Image != "" {
			fmt.Fprintf(&b, `<img src="%s" alt="%s" loading="lazy" />`, esc(c.Image), esc(c.Alt))
		}
		if c.Mark != "" {
			b.WriteString(`<span class="mark">` + esc(c.Mark) + `</span>`)
		}
		fmt.Fprintf(&b, `</span><h%d>%s</h%d>`, h, esc(clip(c.Title, 200)), h)
		if c.Price != "" {
			b.WriteString(`<span class="cost">` + esc(c.Price) + `</span>`)
		}
		b.WriteString(`</a></li>`)
	}
	b.WriteString(`</ul>`)
	return b.String()
}

const shelfCSS = `.shelf{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(220px,44%),1fr));gap:28px 24px;margin:32px 0 0;padding:0;list-style:none}
.good{display:block;color:var(--text);text-decoration:none}.good h2,.good h3{font-size:1.05rem;margin:12px 0 2px;overflow-wrap:anywhere}
.good:hover h2,.good:hover h3{text-decoration:underline}.cost{color:var(--muted)}
.shot{display:block;position:relative;aspect-ratio:1;background:var(--surface);border-radius:var(--radius);overflow:hidden}
section.alt .shot{background:var(--bg)}.shot img{width:100%;height:100%;object-fit:cover;display:block}
.mark{position:absolute;left:10px;top:10px;padding:2px 10px;border-radius:99px;background:var(--text);color:var(--bg);font-size:.8rem}
`

// Prose draws a person's small Markdown, as a page's sections do, for a
// page's own body: everything escaped, a link it may not hold left as words.
func Prose(s string) string { return (&renderer{body: true}).prose(clip(s, MaxText), "", "") }

// Plain is a person's small Markdown as words alone, at most max bytes.
func Plain(s string, max int) string {
	r := &renderer{}
	r.prose(s, "", "")
	return clip(strings.Join(strings.Fields(strings.Join(r.text, " ")), " "), max)
}

func (r *renderer) item(kind string, it Item, path string) string {
	var b strings.Builder
	switch kind {
	case Benefits:
		b.WriteString(`<div class="card">`)
		if it.Image != "" {
			if src, ok := r.addr(it.Image, path+".image", false); ok {
				fmt.Fprintf(&b, `<img class="icon" src="%s" alt="" />`, src)
			}
		}
		b.WriteString(r.heading("h3", it.Title))
		b.WriteString(r.prose(it.Text, path+".text", ""))
		b.WriteString(`</div>`)
	case Testimonials:
		b.WriteString(`<figure class="card quote">`)
		if q := strings.TrimSpace(it.Text); q != "" {
			r.say(plainInline(q))
			fmt.Fprintf(&b, `<blockquote>%s</blockquote>`, r.inline(clip(q, 1200), path+".text"))
		} else {
			r.problem(path+".text", "a testimonial needs its words")
		}
		b.WriteString(`<figcaption>`)
		if it.Image != "" {
			if src, ok := r.addr(it.Image, path+".image", false); ok {
				fmt.Fprintf(&b, `<img class="avatar" src="%s" alt="" />`, src)
			}
		}
		who := esc(clip(strings.TrimSpace(it.Title), 120))
		if role := strings.TrimSpace(it.Role); role != "" {
			who += `<span>` + esc(clip(role, 120)) + `</span>`
		}
		r.say(it.Title, it.Role)
		b.WriteString(`<strong>` + who + `</strong></figcaption></figure>`)
	case FAQ:
		q := strings.TrimSpace(it.Title)
		if q == "" {
			r.problem(path+".title", "a question needs its words")
			return ""
		}
		r.say(plainInline(q))
		fmt.Fprintf(&b, `<details><summary>%s</summary>%s</details>`, r.inline(clip(q, 300), path+".title"), r.prose(it.Text, path+".text", ""))
	case Pricing:
		cls := "card plan"
		if it.Highlight {
			cls += " highlight"
		}
		b.WriteString(`<div class="` + cls + `">`)
		b.WriteString(r.heading("h3", it.Title))
		if pr := strings.TrimSpace(it.Price); pr != "" {
			r.say(pr + " " + it.Period)
			fmt.Fprintf(&b, `<p class="price">%s<span>%s</span></p>`, esc(clip(pr, 40)), esc(clip(strings.TrimSpace(it.Period), 40)))
		}
		var feats []string
		for _, l := range strings.Split(strings.ReplaceAll(it.Text, "\r\n", "\n"), "\n") {
			l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "-*"))
			if l != "" {
				r.say(plainInline(l))
				feats = append(feats, `<li>`+r.inline(clip(l, 300), path+".text")+`</li>`)
			}
		}
		if len(feats) > 0 {
			b.WriteString(`<ul class="features">` + strings.Join(feats, "") + `</ul>`)
		}
		if btn := r.button(it.Label, it.Href, path+".href", "btn"); btn != "" {
			b.WriteString(`<p class="actions">` + btn + `</p>`)
		}
		b.WriteString(`</div>`)
	}
	return b.String()
}

func (r *renderer) button(label, href, path, class string) string {
	label = strings.TrimSpace(label)
	if label == "" {
		return ""
	}
	u, ok := r.link(href, path)
	if !ok {
		return ""
	}
	r.say(label)
	return fmt.Sprintf(`<a class="%s" href="%s">%s</a>`, class, u, esc(clip(label, 80)))
}

// join draws a join section's button: its invite's join link, marked so
// the tracking snippet adds the visitor and page to it.
func (r *renderer) join(s Section, path string) string {
	inv := strings.TrimSpace(s.Invite)
	if inv == "" {
		r.problem(path+".invite", "choose the space invite people join by")
		return ""
	}
	u := r.opts.Joins[inv]
	if u == "" {
		r.problem(path+".invite", fmt.Sprintf("%q is not an open invite that still lets people join: make an open invite in the space's Access tab", clip(inv, 40)))
		return ""
	}
	if !safe(u, false) || !strings.Contains(u, "/join/") {
		r.problem(path+".invite", "the invite's join link is not a guest host's address")
		return ""
	}
	label := strings.TrimSpace(s.Label)
	if label == "" {
		label = "Join"
	}
	r.say(label)
	r.links++
	return fmt.Sprintf(`<a class="btn" data-axiom-join="1" href="%s">%s</a>`, esc(u), esc(clip(label, 80)))
}

// form checks a form section's address: an Axiom form's public link.
func (r *renderer) form(u, path string) (string, bool) {
	u = strings.TrimSpace(u)
	base := strings.TrimSpace(r.opts.FormBase)
	if u == "" {
		r.problem(path, "choose the form to show")
		return "", false
	}
	if !safe(u, false) || base == "" || !strings.HasPrefix(u, base) || strings.ContainsAny(u[len(base):], "/?#") || len(u) == len(base) {
		r.problem(path, fmt.Sprintf("%q is not one of this workspace's form links (it starts with %s)", clip(u, 80), firstNonEmpty(base, "the public address and /f/")))
		return "", false
	}
	r.forms = append(r.forms, u)
	return esc(u) + "?embed=1", true
}

// prose draws a small Markdown: paragraphs, # and ## headings (as h3 and
// h4 inside a section), and - or * lists.
func (r *renderer) prose(s, path, class string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	pOpen := "<p>"
	if class != "" {
		pOpen = `<p class="` + class + `">`
	}
	var out []string
	var para, list []string
	flush := func() {
		if len(para) > 0 {
			var hs, ts []string
			for _, l := range para {
				hs = append(hs, r.inline(l, path))
				ts = append(ts, plainInline(l))
			}
			out = append(out, pOpen+strings.Join(hs, "<br />")+"</p>")
			r.say(strings.Join(ts, "\n"))
			para = nil
		}
		if len(list) > 0 {
			var hs []string
			for _, l := range list {
				hs = append(hs, "<li>"+r.inline(l, path)+"</li>")
				r.say("- " + plainInline(l))
			}
			out = append(out, "<ul>"+strings.Join(hs, "")+"</ul>")
			list = nil
		}
	}
	for _, raw := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(raw)
		switch {
		case t == "":
			flush()
		case strings.HasPrefix(t, "## "):
			flush()
			out = append(out, r.heading(r.under("h4"), t[3:]))
		case strings.HasPrefix(t, "# "):
			flush()
			out = append(out, r.heading(r.under("h3"), t[2:]))
		case strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* "):
			if len(para) > 0 {
				flush()
			}
			list = append(list, strings.TrimSpace(t[2:]))
		default:
			if len(list) > 0 {
				flush()
			}
			para = append(para, t)
		}
	}
	flush()
	return strings.Join(out, "")
}

var (
	linkRE   = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	boldRE   = regexp.MustCompile(`\*\*(.+?)\*\*`)
	italicRE = regexp.MustCompile(`\*([^*\s][^*]*)\*`)
)

// inline escapes a line and draws its links, bold and italics.
func (r *renderer) inline(s, path string) string {
	var sb strings.Builder
	last := 0
	for _, m := range linkRE.FindAllStringSubmatchIndex(s, -1) {
		sb.WriteString(emphasis(esc(s[last:m[0]])))
		label, u := s[m[2]:m[3]], s[m[4]:m[5]]
		if href, ok := r.link(u, path); ok {
			fmt.Fprintf(&sb, `<a href="%s">%s</a>`, href, emphasis(esc(label)))
		} else {
			sb.WriteString(emphasis(esc(label)))
		}
		last = m[1]
	}
	sb.WriteString(emphasis(esc(s[last:])))
	return sb.String()
}

func emphasis(s string) string {
	s = boldRE.ReplaceAllString(s, "<strong>$1</strong>")
	return italicRE.ReplaceAllString(s, "<em>$1</em>")
}

func plainInline(s string) string {
	s = linkRE.ReplaceAllString(s, "$1")
	s = boldRE.ReplaceAllString(s, "$1")
	return italicRE.ReplaceAllString(s, "$1")
}

// link checks a link's address: http(s), mailto, or an anchor on the page.
func (r *renderer) link(u, path string) (string, bool) {
	u = strings.TrimSpace(u)
	if strings.HasPrefix(u, "#") && idRE.MatchString(u[1:]) {
		r.links++
		return u, true
	}
	if !safe(u, true) {
		if u == "" {
			r.problem(path, "the link needs an address")
		} else {
			r.problem(path, fmt.Sprintf("%q is not a link a page may hold: use https://, mailto: or #section", clip(u, 80)))
		}
		return "", false
	}
	r.links++
	return esc(u), true
}

// addr checks an image or script address: http(s) only, or an uploaded
// image (asset:<id>, forge 62f-5) that Options.Assets gives an address.
func (r *renderer) addr(u, path string, _ bool) (string, bool) {
	u = strings.TrimSpace(u)
	if strings.HasPrefix(u, AssetPrefix) {
		id := AssetID(u)
		src, ok := r.opts.Assets[id]
		if id == "" || !ok || src == "" {
			if path != "" {
				r.problem(path, fmt.Sprintf("the uploaded image %q is missing: upload it again or choose another", clip(strings.TrimPrefix(u, AssetPrefix), 40)))
			}
			return "", false
		}
		return esc(src), true
	}
	if !safe(u, false) {
		if path != "" {
			if u == "" {
				r.problem(path, "the image needs an address")
			} else {
				r.problem(path, fmt.Sprintf("%q is not an image address a page may hold: use https://", clip(u, 80)))
			}
		}
		return "", false
	}
	return esc(u), true
}

func safe(u string, link bool) bool {
	if u == "" || len(u) > 2000 {
		return false
	}
	if strings.ContainsAny(u, " \t\r\n\"'<>\\`") {
		return false
	}
	l := strings.ToLower(u)
	if link && strings.HasPrefix(l, "mailto:") {
		return len(u) > len("mailto:") && strings.Contains(u, "@")
	}
	if !strings.HasPrefix(l, "https://") && !strings.HasPrefix(l, "http://") {
		return false
	}
	p, err := url.Parse(u)
	return err == nil && p.Host != ""
}

var colourRE = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)
var fontRE = regexp.MustCompile(`^[A-Za-z0-9 ,'\-]+$`)

func themeOf(t Theme) Theme {
	d := DefaultTheme
	colour := func(v, def string) string {
		if colourRE.MatchString(v) {
			return strings.ToLower(v)
		}
		return def
	}
	out := Theme{
		Background: colour(t.Background, d.Background), Surface: colour(t.Surface, d.Surface),
		Text: colour(t.Text, d.Text), Muted: colour(t.Muted, d.Muted), Accent: colour(t.Accent, d.Accent),
		ButtonText: colour(t.ButtonText, d.ButtonText), Font: d.Font, Width: d.Width, Radius: d.Radius,
	}
	if f := strings.TrimSpace(t.Font); f != "" && len(f) <= 120 && fontRE.MatchString(f) {
		out.Font = f
	}
	if f := strings.TrimSpace(t.HeadingFont); f != "" && len(f) <= 120 && fontRE.MatchString(f) {
		out.HeadingFont = f
	}
	if t.Width >= 720 && t.Width <= 1280 {
		out.Width = t.Width
	}
	if t.Radius > 0 && t.Radius <= 30 {
		out.Radius = t.Radius
	}
	return out
}

// css is the page's stylesheet; every value in it comes from themeOf.
func (r *renderer) css() string {
	t := r.theme
	headings := ""
	if t.HeadingFont != "" {
		headings = "h1,h2,h3,h4{font-family:" + t.HeadingFont + "}\n"
	}
	return fmt.Sprintf(`:root{--bg:%s;--surface:%s;--text:%s;--muted:%s;--accent:%s;--btn-text:%s;--radius:%dpx;--width:%dpx}
*{box-sizing:border-box}html{-webkit-text-size-adjust:100%%}
body{margin:0;background:var(--bg);color:var(--text);font-family:%s;font-size:17px;line-height:1.6}
a{color:var(--accent)}img{max-width:100%%;height:auto}
.wrap{max-width:var(--width);margin:0 auto;padding:0 24px}
section{padding:72px 0}section.alt{background:var(--surface)}
h1{font-size:clamp(2rem,5vw,3.25rem);line-height:1.1;margin:0 0 20px}
h2{font-size:clamp(1.6rem,3.5vw,2.25rem);line-height:1.2;margin:0 0 16px}
h3{font-size:1.2rem;margin:0 0 8px}h4{font-size:1.05rem;margin:0 0 8px}
p{margin:0 0 16px}.lead{font-size:1.2rem;color:var(--muted)}.intro{color:var(--muted);max-width:720px}
.small{font-size:.9rem;color:var(--muted)}
.a-center{text-align:center}.a-center .intro,.a-center .lead{margin-left:auto;margin-right:auto;max-width:720px}
.hero{padding:96px 0}.hero .wrap{display:flex;flex-direction:column;gap:40px;align-items:center}
.hero.a-left .wrap{align-items:flex-start}.hero-img{border-radius:var(--radius);box-shadow:0 20px 50px rgba(0,0,0,.15)}
.actions{display:flex;gap:12px;flex-wrap:wrap;margin-top:24px}.a-center .actions{justify-content:center}
.btn{display:inline-block;padding:12px 22px;border-radius:var(--radius);background:var(--accent);color:var(--btn-text);font-weight:600;text-decoration:none;border:2px solid var(--accent)}
.btn.ghost{background:transparent;color:var(--accent)}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(240px,1fr));gap:24px;margin-top:32px}
.card{background:var(--bg);border-radius:var(--radius);padding:24px;border:1px solid rgba(127,127,127,.2)}
section.alt .card{background:var(--bg)}section:not(.alt) .card{background:var(--surface)}
.icon{width:48px;height:48px;margin-bottom:12px}
.quote blockquote{margin:0 0 16px;font-size:1.05rem}.quote figcaption{display:flex;gap:12px;align-items:center}
.quote figcaption span{display:block;font-weight:400;color:var(--muted);font-size:.9rem}
.avatar{width:44px;height:44px;border-radius:50%%;object-fit:cover}
.plan.highlight{border:2px solid var(--accent)}.price{font-size:2rem;font-weight:700;margin:8px 0}
.price span{font-size:1rem;font-weight:400;color:var(--muted);margin-left:4px}
.features{padding-left:20px}.features li{margin-bottom:6px}
.faq-list{margin-top:24px;max-width:800px}details{border-bottom:1px solid rgba(127,127,127,.25);padding:16px 0}
summary{cursor:pointer;font-weight:600}details p{margin:12px 0 0}
.form-frame{width:100%%;min-height:640px;border:0;margin-top:16px;border-radius:var(--radius);background:var(--bg)}
figure{margin:0}.image figcaption{color:var(--muted);font-size:.9rem;margin-top:8px;text-align:center}
.footer{padding:40px 0;border-top:1px solid rgba(127,127,127,.2)}
@media (min-width:900px){.hero.a-left .wrap{flex-direction:row}.hero.a-left .hero-copy{flex:1}.hero.a-left .hero-img{flex:1;max-width:50%%}}
`, t.Background, t.Surface, t.Text, t.Muted, t.Accent, t.ButtonText, t.Radius, t.Width, t.Font) + headings
}

func alignOf(a, def string) string {
	switch a {
	case "left", "center":
		return a
	}
	return def
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}

func esc(s string) string { return html.EscapeString(s) }

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut]
}
