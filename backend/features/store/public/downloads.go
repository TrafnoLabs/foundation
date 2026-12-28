package storepublic

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text/storehtml"
	"github.com/gin-gonic/gin"
)

// What a buyer gets that is not posted (forge 74c-1): files, each by a link
// that works a number of times until a day, licence keys, and text to copy.
// store.order.deliver hands them over once an order is paid; everything here
// is asked of the order again each time, so that a refund ends it at once.

const (
	entityFile     = "storeFile"
	entityDownload = "storeDownload"
	entityKey      = "storeKey"

	resumeFor = 24 * time.Hour // how long a download may go on after a break without counting again
	maxKeys   = 500
)

var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// handed is what was handed over for a line of an order.
type handed struct {
	Line     float64 `json:"line"`
	Download string  `json:"download"`
	Short    float64 `json:"short"`
}

type link struct {
	ID      string                       `json:"_id"`
	Order   string                       `json:"order"`
	Line    float64                      `json:"line"`
	Product string                       `json:"product"`
	Limit   float64                      `json:"limit"`
	Until   string                       `json:"until"`
	Used    map[string]float64           `json:"used"`
	Seen    map[string]map[string]string `json:"seen"`
	Asked   string                       `json:"asked"`
}

type soldFile struct {
	ID      string  `json:"_id"`
	Product string  `json:"product"`
	Name    string  `json:"name"`
	File    fileRef `json:"file"`
	Version float64 `json:"version"`
}

// key names the file's version, as store.download.use counts it.
func (f soldFile) key() string { return f.ID + ":" + strconv.Itoa(max(1, int(f.Version))) }

func (l link) ended(now time.Time) bool {
	until, err := time.Parse(time.RFC3339, l.Until)
	return err == nil && !now.Before(until)
}

func (l link) left(f soldFile) int { return max(0, int(l.Limit)-int(l.Used[f.key()])) }

// over is whether the money for a line was given back.
func (o *order) over(line int) bool {
	if o.Payment != "paid" && o.Payment != "partRefunded" || o.Dispute != nil && o.Dispute.Status == "lost" || line < 0 || line >= len(o.Lines) {
		return true
	}
	return o.Lines[line].Back >= max(1, o.Lines[line].Quantity)
}

// keys are the licence keys given with an order, by line from 0.
func (v *visit) keys(o *order) map[int][]string {
	if len(o.Delivered) == 0 {
		return nil
	}
	out := map[int][]string{}
	for _, k := range many[struct {
		Key  string  `json:"key"`
		Line float64 `json:"line"`
		Rank float64 `json:"rank"`
	}](v.shop, data.Query{Entity: entityKey, Where: map[string]json.RawMessage{"order": quote(o.ID)}, Limit: maxKeys}) {
		out[int(k.Line)-1] = append(out[int(k.Line)-1], k.Key)
	}
	return out
}

// got is what the buyer has of a line that is not posted, or what is said
// in its place; ready is false while it is still being handed over.
func (v *visit) got(o *order, i int, p product, keys map[int][]string) (got *storehtml.Got, says string, ready bool) {
	at := slices.IndexFunc(o.Delivered, func(h handed) bool { return int(h.Line) == i+1 })
	switch {
	case o.over(i):
		return nil, "Your money for this was given back, so there is nothing to download.", true
	case at < 0:
		return nil, "It is being made ready for you, which takes a moment. It appears on this page.", false
	}
	got = &storehtml.Got{Keys: keys[i], Copy: strings.TrimSpace(p.Snippet)}
	if n := int(o.Delivered[at].Short); n > 0 {
		got.Owed = "The shop has just run out of keys. It knows, and yours is on this page as soon as there is one."
	}
	files := many[soldFile](v.shop, data.Query{Entity: entityFile, Where: map[string]json.RawMessage{"product": quote(o.Lines[i].Product)}, Sort: []data.Sort{{Field: "at"}}, Limit: 50})
	if len(files) == 0 {
		return got, "", true
	}
	var l link
	if ok, err := one(v.shop, entityDownload, o.Delivered[at].Download, &l); err != nil || !ok {
		v.fail(err)
		return got, "", err == nil
	}
	ended, out := l.ended(v.d.now()), false
	for _, f := range files {
		g := storehtml.GotFile{Name: f.Name, Size: f.File.Size}
		switch left := l.left(f); {
		case ended:
			g.Says = "The time to download it is over."
		case left == 0:
			g.Says, out = "You have downloaded it as often as you can.", true
		case left == 1:
			g.Says = "You can download it once more."
		default:
			g.Says = fmt.Sprintf("You can download it %d more times.", left)
		}
		if !ended && l.left(f) > 0 {
			g.Href = v.at("d", l.ID) + "/" + f.ID
		}
		got.Files = append(got.Files, g)
	}
	if until, err := time.Parse(time.RFC3339, l.Until); err == nil && !ended {
		got.Until = until.UTC().Format("January 2, 2006")
	}
	if got.Asked = l.Asked != ""; !got.Asked && (ended || out) {
		got.Ask = v.at("d", l.ID) + "/ask"
	}
	return got, "", true
}

// linked is the download link of a request and the order it is for,
// answering itself when there is none.
func (v *visit) linked() (l link, o *order) {
	token := v.c.Param("token")
	if tokenPattern.MatchString(token) {
		if ok, err := one(v.shop, entityDownload, token, &l); err != nil {
			v.fail(err)
		} else if ok {
			o = v.order(l.Order)
		}
	}
	switch {
	case o == nil:
		v.missing("Download")
	case o.over(int(l.Line) - 1):
		say(v.c, http.StatusGone, v.dressed(), "This is over", "The money for it was given back, so there is nothing to download any more.")
		o = nil
	}
	return l, o
}

// download sends a file somebody bought, streamed from the object store and
// from where a broken download stopped. It counts before the first byte.
func (s *server) download(c *gin.Context) {
	v := s.reach(c, s.deps(), "download", 0.5, 30)
	if v == nil {
		return
	}
	l, o := v.linked()
	if o == nil {
		return
	}
	var f soldFile
	if id := c.Param("file"); idPattern.MatchString(id) {
		if ok, err := one(v.shop, entityFile, id, &f); err != nil {
			v.fail(err)
		} else if !ok || f.Product != l.Product {
			f = soldFile{}
		}
	}
	if v.failed != nil || f.ID == "" || v.d.Files == nil {
		v.missing("File")
		return
	}
	size, etag := f.File.Size, `"`+f.File.ID+`"`
	from, to, part := byteRange(c.Request.Header, etag, size)
	if from >= size && size > 0 {
		c.Header("Content-Range", fmt.Sprintf("bytes */%d", size))
		c.Status(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	who := visitorOf(c, l.ID)
	if c.Request.Method != http.MethodHead && !(from > 0 && l.goesOn(f, who, v.d.now())) {
		if res := v.command("store.download.use", l.ID, map[string]any{"file": f.ID, "by": who}); res.Common.Code >= 500 {
			trouble(c, errors.New(res.Common.Message))
			return
		} else if res.Common.Code >= 300 {
			v.usedUp(l, o)
			return
		}
	}
	var body io.ReadCloser
	if c.Request.Method != http.MethodHead {
		rc, _, ok, err := v.d.Files(c.Request.Context(), v.tenant, f.File.ID)
		if err != nil {
			trouble(c, err)
			return
		}
		if !ok {
			v.missing("File")
			return
		}
		body = rc
		defer body.Close()
		if from > 0 {
			if _, err := io.CopyN(io.Discard, body, from); err != nil {
				trouble(c, err)
				return
			}
		}
	}
	h := c.Writer.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", attachment(f))
	h.Set("Content-Length", strconv.FormatInt(to-from+1, 10))
	h.Set("Accept-Ranges", "bytes")
	h.Set("ETag", etag)
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	status := http.StatusOK
	if part {
		status = http.StatusPartialContent
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, size))
	}
	c.Status(status)
	if body == nil {
		return
	}
	if _, err := io.CopyN(c.Writer, body, to-from+1); err != nil && c.Request.Context().Err() == nil {
		log.With("file", f.ID).Error(v.args.Context(), err, "a download stopped before its end")
	}
}

// goesOn is whether who started downloading the file's version lately, so
// that going on where it stopped does not count again.
func (l link) goesOn(f soldFile, who string, now time.Time) bool {
	at, err := time.Parse(time.RFC3339, l.Seen[f.key()][who])
	return err == nil && now.Sub(at) < resumeFor
}

// visitorOf is a word that is the same for a visitor of one link and tells
// nothing about them.
func visitorOf(c *gin.Context, token string) string {
	sum := sha256.Sum256([]byte(token + " " + calendarbook.ClientKey(c)))
	return base64.RawURLEncoding.EncodeToString(sum[:9])
}

func attachment(f soldFile) string {
	name := f.File.Name
	if name == "" {
		name = f.Name
	}
	if s := mime.FormatMediaType("attachment", map[string]string{"filename": name}); s != "" {
		return s
	}
	return "attachment"
}

// byteRange is the first and last byte a request asks for, and whether that
// is less than all. Several ranges, or one of a file that was replaced since,
// give the whole file, as HTTP allows. A start past the end is given back as
// it is, to be refused.
func byteRange(h http.Header, etag string, size int64) (from, to int64, part bool) {
	whole := func() (int64, int64, bool) { return 0, size - 1, false }
	spec, ok := strings.CutPrefix(h.Get("Range"), "bytes=")
	if !ok || strings.Contains(spec, ",") || size == 0 || h.Get("If-Range") != "" && h.Get("If-Range") != etag {
		return whole()
	}
	a, b, ok := strings.Cut(strings.TrimSpace(spec), "-")
	if !ok {
		return whole()
	}
	if a == "" { // the last so many
		n, err := strconv.ParseInt(b, 10, 64)
		if err != nil || n <= 0 {
			return whole()
		}
		return max(0, size-n), size - 1, true
	}
	from, err := strconv.ParseInt(a, 10, 64)
	if err != nil || from < 0 {
		return whole()
	}
	to = size - 1
	if b != "" {
		n, err := strconv.ParseInt(b, 10, 64)
		if err != nil || n < from {
			return whole()
		}
		to = min(n, size-1)
	}
	return from, to, true
}

// usedUp answers a download that is not given, with the way to ask for more.
func (v *visit) usedUp(l link, o *order) {
	v.own("same-origin", "'self'")
	v.c.Header("Cache-Control", "no-store")
	got := &storehtml.Got{Asked: l.Asked != ""}
	if !got.Asked {
		got.Ask = v.at("d", l.ID) + "/ask"
	}
	says := "This was downloaded as often as it may be."
	if l.ended(v.d.now()) {
		says = "The time to download this is over."
	}
	v.c.String(http.StatusForbidden, storehtml.UsedUp(v.dressed(), says, got).HTML)
}

// askAgain asks the shop to let a buyer download again.
func askAgain(v *visit, _ url.Values) {
	l, o := v.linked()
	if o == nil {
		return
	}
	if res := v.command("store.download.ask", l.ID, map[string]any{}); res.Common.Code >= 300 {
		trouble(v.c, errors.New(res.Common.Message))
		return
	}
	say(v.c, http.StatusOK, v.dressed(), "The shop was asked", "Open your order's page again later: it says when you can download again.")
}
