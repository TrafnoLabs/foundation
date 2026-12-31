package docs

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// EntityVersion is the version entity type's id (forge 35b-4): a kept copy
// of a page's document, its snapshot in the tenant's file bucket.
const EntityVersion = "docsVersion"

// MaxSnapshotBytes is the largest document a version keeps: the largest
// document file.
const MaxSnapshotBytes = int64(volumeservice.MaxDocumentBytes)

// Snapshot keeps a page's document as it is now in the snapshots and
// returns the object's id and the document's hash. The caller must be able
// to change the page (or be the docs app's own trigger).
func (d Deps) Snapshot(args features.ServiceArgs, pageID string) (id, hash string, err error) {
	page, file, err := d.pageAndFile(args, pageID, "write")
	if err != nil {
		return "", "", err
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return "", "", fmt.Errorf("the page's document cannot be read")
	}
	if int64(len(raw)) > MaxSnapshotBytes {
		return "", "", fmt.Errorf("the page's document is too large to keep a version of")
	}
	sum := sha256.Sum256(raw)
	hash = hex.EncodeToString(sum[:])
	if d.Files == nil {
		return "", "", errors.New("versions are not kept here")
	}
	ref, err := d.Files.Put(args.Context(), args.Principal.TenantID, args.Principal.UserID, fmt.Sprintf("page-%s-%s.doc.json", page["_id"], hash[:12]), "application/json", bytes.NewReader(raw), MaxSnapshotBytes)
	if err != nil {
		return "", "", log.Wrap(err)
	}
	return ref.ID, hash, nil
}

// Copy is a page as somebody passes it on (forge 60k-1).
type Copy struct {
	File        records.FileRef
	Title, Text string
	Hash        string // the page's own, to see when it has changed since
	Suggestions bool   // whether some were left out
}

// CopyPage keeps a page's document as it is now, suggestions left out, as a
// file args' principal uploaded, for a record's file field; they must be
// able to read the page.
func (d Deps) CopyPage(args features.ServiceArgs, pageID string) (Copy, error) {
	page, file, err := d.pageAndFile(args, pageID, "read")
	if err != nil {
		return Copy{}, err
	}
	if page["trashedAt"] != nil && page["trashedAt"] != "" {
		return Copy{}, fmt.Errorf("the page is in the trash")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return Copy{}, fmt.Errorf("the page's document cannot be read")
	}
	doc, err := prosemirror.Parse(raw)
	if err != nil {
		return Copy{}, fmt.Errorf("the page's document cannot be read")
	}
	if d.Files == nil {
		return Copy{}, errors.New("copies are not kept here")
	}
	plain := prosemirror.RejectSuggestions(doc)
	was, _ := json.Marshal(doc)
	now, _ := json.Marshal(plain)
	out, err := json.Marshal(prosemirror.File{Format: prosemirror.Format, Doc: plain})
	if err != nil {
		return Copy{}, log.Wrap(err)
	}
	if int64(len(out)) > MaxSnapshotBytes {
		return Copy{}, fmt.Errorf("the page's document is too large to copy")
	}
	sum := sha256.Sum256(raw)
	c := Copy{Title: PageTitle(page), Text: prosemirror.PlainText(plain), Hash: hex.EncodeToString(sum[:]), Suggestions: !bytes.Equal(was, now)}
	c.File, err = d.Files.Put(args.Context(), args.Principal.TenantID, args.Principal.UserID, fmt.Sprintf("page-%s-%s.doc.json", page["_id"], c.Hash[:12]), "application/json", bytes.NewReader(out), MaxSnapshotBytes)
	return c, log.Wrap(err)
}

// Version is what a version record holds that its readers use.
type Version struct {
	ID       string
	Page     string
	Snapshot string
	Name     string
	At       time.Time
}

// ReadVersion reads a version record and its page, as the docs service,
// checking that args' principal has access ("read" or "write") to the
// page: versions are its history, so whoever may see the page may see
// them (the editor shows them to those who may change it).
func (d Deps) ReadVersion(args features.ServiceArgs, id, access string) (Version, map[string]any, error) {
	if !validRecordID(id) {
		return Version{}, nil, fmt.Errorf("there is no version %s", id)
	}
	svc := features.ServiceArgs{Ctx: args.Context(), Principal: features.ServicePrincipalFor(args.Principal.TenantID, "docs")}
	r, _, err := data.Get(svc, d.Records, EntityVersion, id)
	if err != nil {
		return Version{}, nil, err
	}
	if r == nil {
		return Version{}, nil, fmt.Errorf("there is no version %s", id)
	}
	v := Version{ID: id}
	_ = json.Unmarshal(r["page"], &v.Page)
	_ = json.Unmarshal(r["snapshot"], &v.Snapshot)
	_ = json.Unmarshal(r["name"], &v.Name)
	var at string
	_ = json.Unmarshal(r["at"], &at)
	v.At, _ = time.Parse(time.RFC3339, at)
	page, _, err := d.pageAndFile(args, v.Page, access)
	if err != nil {
		return Version{}, nil, err
	}
	return v, page, nil
}

// SnapshotOf reads a version's document.
func (d Deps) SnapshotOf(args features.ServiceArgs, v Version) ([]byte, error) {
	if d.Files == nil {
		return nil, errors.New("versions are not kept here")
	}
	rc, _, ok, err := d.Files.Open(args.Context(), args.Principal.TenantID, v.Snapshot)
	if err != nil {
		return nil, log.Wrap(err)
	}
	if !ok {
		return nil, fmt.Errorf("version %s has lost its document", v.ID)
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, MaxSnapshotBytes+1))
}

// RemoveSnapshot deletes a version's document (a version thinned away), as
// the docs app's trigger or someone who may change the page.
func (d Deps) RemoveSnapshot(args features.ServiceArgs, pageID, snapshot string) error {
	if _, _, err := d.pageAndFile(args, pageID, "write"); err != nil {
		return err
	}
	if d.Files == nil || snapshot == "" {
		return nil
	}
	return d.Files.Delete(args.Context(), args.Principal.TenantID, snapshot)
}

// Restore puts a version's document back as the page's, through the
// page's room while it is open (collabservice.RestoreDoc), as args'
// principal, who must be able to change the page. Others see it at once
// and later edits by anyone stay theirs.
func (d Deps) Restore(args features.ServiceArgs, versionID string) (live bool, err error) {
	v, _, err := d.ReadVersion(args, versionID, "write")
	if err != nil {
		return false, err
	}
	raw, err := d.SnapshotOf(args, v)
	if err != nil {
		return false, err
	}
	if d.Collab == nil {
		return false, errors.New("pages cannot be edited here")
	}
	ref, _ := json.Marshal(map[string]string{"page": v.Page})
	resp := d.Collab.RestoreDoc(collabservice.RestoreDocArgs{ServiceArgs: args, Kind: DocumentKind, Ref: ref, Doc: raw})
	if resp.Common.Code >= 300 {
		return false, errors.New(resp.Common.Message)
	}
	return resp.Live, nil
}

// VersionDiff is a version's derived Markdown against the page's now, by
// lines, as text.diff gives it.
type VersionDiff struct {
	Before string      `json:"before"`
	After  string      `json:"after"`
	Hunks  []text.Hunk `json:"hunks"`
}

// Diff compares a version with the page's document as it is saved now.
func (d Deps) Diff(args features.ServiceArgs, versionID string) (VersionDiff, error) {
	v, _, err := d.ReadVersion(args, versionID, "read")
	if err != nil {
		return VersionDiff{}, err
	}
	old, err := d.SnapshotOf(args, v)
	if err != nil {
		return VersionDiff{}, err
	}
	_, file, err := d.pageAndFile(args, v.Page, "read")
	if err != nil {
		return VersionDiff{}, err
	}
	now, err := os.ReadFile(file)
	if err != nil {
		return VersionDiff{}, fmt.Errorf("the page's document cannot be read")
	}
	return DiffDocuments(old, now), nil
}

// DiffDocuments diffs two document files' derived Markdown by lines.
func DiffDocuments(before, after []byte) VersionDiff {
	md := func(raw []byte) string {
		doc, err := prosemirror.Parse(raw)
		if err != nil {
			return ""
		}
		return prosemirror.Markdown(prosemirror.RejectSuggestions(doc))
	}
	a, b := md(before), md(after)
	return VersionDiff{Before: a, After: b, Hunks: text.Diff(a, b, "lines")}
}

// pageAndFile reads a page as the docs service and checks args' access to
// it, returning its record and its document file.
func (d Deps) pageAndFile(args features.ServiceArgs, pageID, access string) (map[string]any, string, error) {
	page, failed := readPage(args, CollabDeps{Root: d.Root, Records: d.Records}, pageID)
	if failed != nil {
		return nil, "", errors.New(failed.Message)
	}
	volume := fmt.Sprint(page["volume"])
	if !MayPage(args.Context(), args.Principal, volume, page, access) {
		return nil, "", fmt.Errorf("you may not %s page %s", map[string]string{"read": "read", "write": "change"}[access], pageID)
	}
	dir, err := VolumeDir(d.Root, args.Principal, volume)
	if err != nil {
		return nil, "", fmt.Errorf("there is no page %s", pageID)
	}
	volumeservice.Hold(args.Context(), dir, dir) // what reads the page's text comes through here
	return page, dir + "/" + PagesFolder + "/" + pageID + ".doc.json", nil
}

// validRecordID is a record id of any app: letters, digits, - and _.
func validRecordID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// Kept is a version as thinning sees it.
type Kept struct {
	ID    string    `json:"_id"`
	At    time.Time `json:"at"`
	Named bool      `json:"named"`
}

// Thin is the unnamed versions to drop as they age (35b-4): every version
// of the last day is kept, then the newest of each hour for a week, of
// each day for ninety days, and of each week after that. Named versions
// and the newest version are always kept.
func Thin(versions []Kept, now time.Time) []string {
	vs := append([]Kept(nil), versions...)
	sort.SliceStable(vs, func(i, j int) bool { return vs[i].At.After(vs[j].At) })
	seen := map[string]bool{}
	var drop []string
	for i, v := range vs {
		if i == 0 || v.Named {
			continue
		}
		age := now.Sub(v.At)
		var bucket string
		switch {
		case age < 24*time.Hour:
			continue
		case age < 7*24*time.Hour:
			bucket = "h" + v.At.UTC().Format("2006010215")
		case age < 90*24*time.Hour:
			bucket = "d" + v.At.UTC().Format("20060102")
		default:
			y, w := v.At.UTC().ISOWeek()
			bucket = fmt.Sprintf("w%d-%d", y, w)
		}
		if seen[bucket] {
			drop = append(drop, v.ID)
			continue
		}
		seen[bucket] = true // the newest of its bucket, since vs runs newest first
	}
	return drop
}
