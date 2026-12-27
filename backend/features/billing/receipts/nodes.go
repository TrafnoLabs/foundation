// Package receipts has the nodes the Billing app reads receipts with (forge
// 55f-2): Keep receipt takes a file into the inbox, Read receipt opens it in
// a child process, and Check receipt holds what a model read against the
// words it read it from. The model is asked by a graph, billing-readReceipt.
package receipts

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"path"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/billing/books"
	"github.com/SgtFlame/foundation/backend/features/billing/statement"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/text/receipt"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
)

// The nodes' ids.
const (
	KeepID  = "receipt.keep"
	ReadID  = "receipt.read"
	CheckID = "receipt.check"
)

var log = logging.In("billing").Tags("receipts")

// Deps are what the nodes work with, given when a graph runs.
type Deps struct {
	Files recordsfiles.Files
	// Held are the ids of the files in a value that name a record holding
	// them which the caller may read (recordsdata.HeldFiles)
	Held func(args features.ServiceArgs, raw json.RawMessage) ([]string, error)
	// Read opens a receipt: receipt.Child in a server
	Read receipt.Reader
}

var filePin = cognition.Pin{ID: "file", Name: "File", Type: "json", Description: "The file: {id} the caller uploaded, or {id, heldBy: {entity, record, field}} held by a record the caller may read"}

// Contribute registers the nodes, and Split payments (forge 55l-2) and
// those of bank statements (forge 55l-1), which the billing app's graphs
// need as well; deps is read when one runs.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	books.Contribute(reg)
	statement.Contribute(reg)
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: KeepID, Source: "billing", Order: 1200}, Title: "Keep receipt", Category: "Billing", Effects: true,
		Description: "Takes a receipt's file into the caller's own keeping: a file somebody else's record holds, such as an email's attachment, is copied as an upload of the caller's, so a command of theirs may set it; one the caller uploaded is given back as it is. The hash is of the file's bytes, the same for the same file however often it is sent. Kind is what it is by its own bytes: image, pdf, heic (Apple's photo format, which is not read) or empty for anything else.",
		Example:     "Keep receipt of an email's attachment, then send billing.receipt.file with the file and its hash",
		Tags:        []string{"receipt", "file", "copy", "hash", "expense"},
		Sample: cognition.Values{"file": map[string]any{"id": "f-1", "name": "receipt.jpg", "size": 240000, "contentType": "image/jpeg"},
			"hash": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08", "kind": "image", "problem": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), filePin},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("file", "File", "json", "The file a command of the caller's may set: {id, name, size, contentType}; nothing with a problem"),
				cognition.DataPin("hash", "Hash", "string", "The SHA-256 of its bytes, in hexadecimal"),
				cognition.DataPin("kind", "Kind", "string", "image, pdf, heic or empty"),
				cognition.DataPin("problem", "Problem", "string", "Why it cannot be kept, or empty")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			out := cognition.Values{"file": nil, "hash": "", "kind": "", "problem": ""}
			d := deps()
			ref, raw, own, err := open(x.ServiceArgs, d, in["file"])
			if err != nil {
				return refused(out, err)
			}
			sum := sha256.Sum256(raw)
			out["hash"], out["kind"] = hex.EncodeToString(sum[:]), receipt.Kind(raw)
			if !own {
				p := x.Principal
				if ref, err = d.Files.Put(x.Context(), p.TenantID, p.UserID, name(ref.Name), ref.ContentType, bytes.NewReader(raw), receipt.MaxBytes); err != nil {
					return nil, "", log.Wrap(err)
				}
			}
			out["file"] = map[string]any{"id": ref.ID, "name": ref.Name, "size": ref.Size, "contentType": ref.ContentType}
			return out, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ReadID, Source: "billing", Order: 1201}, Title: "Read receipt", Category: "Billing", External: true, Effects: true,
		Description: "Opens a receipt, a photo (JPEG, PNG or WebP) or a PDF, in a limited child process and gives what a model can read: a PDF's text, line by line, or small plain pictures of the photo or the scanned pages (at most three; a long till roll is cut into parts from top to bottom). The pictures are drawn again from the pixels, so nothing else in the file comes along. A file that cannot be read gives a Problem in words for the person who sent it. Join Pictures and Text to Ask model.",
		Example:     "Read receipt of billingReceipt's file, then Ask model for its vendor, date and total with the pictures",
		Tags:        []string{"receipt", "photo", "pdf", "picture", "expense", "ocr"},
		Sample:      cognition.Values{"kind": "pdf", "text": "Paper & Ink\n3 December 2026\nTotal $24.90", "pictures": chatservice.Pictures{}, "problem": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), filePin},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("kind", "Kind", "string", "image or pdf"),
				cognition.DataPin("text", "Text", "string", "A PDF's text; empty for a photo or a scan"),
				cognition.DataPin("pictures", "Pictures", toolsnodes.TypePictures, "What to show a model; none when there is text"),
				cognition.DataPin("problem", "Problem", "string", "Why it cannot be read, or empty")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			out := cognition.Values{"kind": "", "text": "", "pictures": chatservice.Pictures{}, "problem": ""}
			d := deps()
			_, raw, _, err := open(x.ServiceArgs, d, in["file"])
			if err != nil {
				return refused(out, err)
			}
			read := d.Read
			if read == nil {
				read = receipt.InProcess
			}
			r, err := read(x.Context(), raw)
			var bad receipt.Unreadable
			if errors.As(err, &bad) {
				out["problem"] = sentence(bad.Error())
				return out, cognition.Then, nil
			}
			if err != nil {
				return nil, "", log.Wrap(err)
			}
			pictures := make(chatservice.Pictures, len(r.Pictures))
			for i, p := range r.Pictures {
				pictures[i] = chatservice.Image{MIME: p.MIME, Data: p.Data}
			}
			out["kind"], out["text"], out["pictures"] = r.Kind, r.Text, pictures
			return out, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CheckID, Source: "billing", Order: 1202}, Title: "Check receipt", Category: "Billing",
		Description: "Holds what a model read from a receipt against the words it says it read it from. A value with no words, or whose digits are not in them, or whose words are not in the receipt's text, comes out blank; a tax not below the total too. It says whether the receipt is in another currency than the books, whether an expense can be drafted from it, and in Notes what a person must look at, such as a date printed 03/04 that could be either day.",
		Example:     "Check receipt of Ask model's value with Read receipt's text and the business settings' currency, before drafting an expense",
		Tags:        []string{"receipt", "check", "quote", "amount", "date", "expense"},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "found", Name: "Found", Type: "json", Description: "What the model read: {vendor, date, total, tax, currency}, each {value, quote}"},
				{ID: "text", Name: "Text", Type: "string", Optional: true, Description: "The receipt's text, where it has some"},
				{ID: "currency", Name: "Currency", Type: "string", Optional: true, Description: "The currency the books are kept in, such as usd"},
				{ID: "now", Name: "Now", Type: "string", Optional: true, Description: "The time to check dates against, RFC 3339; the clock's when unjoined"},
			},
			Out: []cognition.Pin{cognition.DataPin("receipt", "Receipt", "json", "{vendor, date, total, tax, currency, foreign, complete, notes}")},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			f, err := cognition.Get[Fields](in, "found")
			if err != nil {
				f = Fields{} // an answer in another shape read nothing
			}
			text, _ := cognition.Get[string](in, "text")
			books, _ := cognition.Get[string](in, "currency")
			now := time.Now().UTC()
			if s, _ := cognition.Get[string](in, "now"); s != "" {
				if t, err := time.Parse(time.RFC3339, s); err == nil {
					now = t
				}
			}
			var v map[string]any
			b, _ := json.Marshal(Check(f, text, books, now))
			_ = json.Unmarshal(b, &v)
			return cognition.Values{"receipt": v}, "", nil
		},
	})
}

// problem is what a person is told of a file that cannot be used.
type problem string

func (p problem) Error() string { return string(p) }

func refused(out cognition.Values, err error) (cognition.Values, string, error) {
	var p problem
	if !errors.As(err, &p) {
		return nil, "", err
	}
	out["problem"] = string(p)
	return out, cognition.Then, nil
}

// open reads the whole of a file the caller may use: one they uploaded (own)
// or one held by a record they may read.
func open(args features.ServiceArgs, d Deps, v any) (ref records.FileRef, raw []byte, own bool, err error) {
	if d.Files == nil {
		return ref, nil, false, log.Code("files_unavailable").Errorf("files are not kept here")
	}
	b, _ := json.Marshal(v)
	var asked struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(b, &asked) != nil || asked.ID == "" {
		return ref, nil, false, problem("There is no file.")
	}
	gone := problem("The file is no longer there.")
	ctx, p := args.Context(), args.Principal
	by, ok, err := d.Files.Uploader(ctx, p.TenantID, asked.ID)
	if err != nil {
		return ref, nil, false, log.Wrap(err)
	}
	if !ok {
		return ref, nil, false, gone
	}
	// An app's uploads are kept under no user, and any app may set them, as
	// the record commands have it
	own = by == p.UserID && (p.UserID != 0 || p.Kind == features.PrincipalApp)
	if !own {
		held := []string(nil)
		if d.Held != nil {
			if held, err = d.Held(args, b); err != nil {
				return ref, nil, false, log.Wrap(err)
			}
		}
		if len(held) == 0 || held[0] != asked.ID {
			return ref, nil, false, gone
		}
	}
	r, ref, ok, err := d.Files.Open(ctx, p.TenantID, asked.ID)
	if err != nil {
		return ref, nil, false, log.Wrap(err)
	}
	if !ok {
		return ref, nil, false, gone
	}
	defer func() { _ = r.Close() }()
	if raw, err = io.ReadAll(io.LimitReader(r, receipt.MaxBytes+1)); err != nil {
		return ref, nil, false, log.Wrap(err)
	}
	if len(raw) > receipt.MaxBytes {
		return ref, nil, false, problem("The file is over 15 MB.")
	}
	return ref, raw, own, nil
}

// name is a file name that is kept: a stranger's may be anything.
func name(s string) string {
	s = strings.TrimSpace(path.Base(strings.ReplaceAll(s, "\\", "/")))
	if s == "" || s == "." || s == "/" {
		return "receipt"
	}
	if r := []rune(s); len(r) > 120 {
		s = string(r[len(r)-120:])
	}
	return s
}

func sentence(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}
