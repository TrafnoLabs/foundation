package git

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/web"
)

// Git LFS (forge 393j-2): a large file's bytes are at the host's LFS
// server, and git holds a small pointer that names them by their SHA-256.
// This is the batch API with the basic transfer every server has
// (https://github.com/git-lfs/git-lfs/tree/main/docs/api).

// Pointer is what git holds of a file kept with Git LFS.
type Pointer struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

const pointerHead = "version https://git-lfs.github.com/spec/v1\n"

var pointerRest = regexp.MustCompile(`(?m)^oid sha256:([0-9a-f]{64})\nsize ([0-9]+)$`)

// PointerTo is the pointer to some bytes.
func PointerTo(data []byte) Pointer {
	sum := sha256.Sum256(data)
	return Pointer{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))}
}

// ParsePointer reads a file of git as a pointer; ok is false for one that
// is the file itself.
func ParsePointer(data []byte) (Pointer, bool) {
	if len(data) > 1024 || !bytes.HasPrefix(data, []byte(pointerHead)) {
		return Pointer{}, false
	}
	m := pointerRest.FindSubmatch(data)
	if m == nil {
		return Pointer{}, false
	}
	size, err := strconv.ParseInt(string(m[2]), 10, 64)
	return Pointer{SHA256: string(m[1]), Size: size}, err == nil
}

// Bytes is the pointer as git holds it.
func (p Pointer) Bytes() []byte {
	return fmt.Appendf(nil, "%soid sha256:%s\nsize %d\n", pointerHead, p.SHA256, p.Size)
}

// Missing says that a pointer's file is not at the LFS server.
func (p Pointer) Missing(path string) *connectors.Error {
	return connectors.Errorf(connectors.CodeNotFound, "%s is kept with Git LFS, but its content was never sent there: whoever has it runs git lfs push --all", path)
}

// LFS is a repository's LFS server; nil when the type reaches none.
type LFS struct {
	url, user, token string
	hc               *http.Client
}

// NewLFS is the LFS server of the repository at a clone URL, signed in to
// as the repository is. hc's own time limit is left aside, since a large
// file may take longer: each call's context bounds it.
func NewLFS(clone, user, token string, hc *http.Client) *LFS {
	clone = strings.TrimRight(clone, "/")
	if !strings.HasSuffix(clone, ".git") {
		clone += ".git"
	}
	out := &LFS{url: clone + "/info/lfs/objects/batch", user: user, token: token, hc: &http.Client{}}
	if hc != nil {
		out.hc.Transport = hc.Transport
	}
	return out
}

type lfsError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type lfsAction struct {
	Href   string            `json:"href"`
	Header map[string]string `json:"header"`
}

type lfsObject struct {
	OID     string               `json:"oid"`
	Size    int64                `json:"size"`
	Error   *lfsError            `json:"error"`
	Actions map[string]lfsAction `json:"actions"`
}

const lfsMedia = "application/vnd.git-lfs+json"

// lfsRefused is a refusal of the LFS server about a file. It is about that
// file or its storage, never the connection's sign-in, which git's own
// calls would have found out: so it is invalid, and not tried again.
func lfsRefused(what string, status int, message string) *connectors.Error {
	if message == "" {
		message = http.StatusText(status)
	}
	if status == http.StatusTooManyRequests || status >= 500 && status != http.StatusNotImplemented && status != http.StatusInsufficientStorage && status != 509 {
		return &connectors.Error{Code: connectors.CodeUnavailable, Message: fmt.Sprintf("Git LFS: %s: %s", what, message), Retry: true}
	}
	return connectors.Errorf(connectors.CodeInvalid, "Git LFS refused %s: %s", what, message).NotRetryable()
}

func lfsLost(ctx context.Context, what string) *connectors.Error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &connectors.Error{Code: connectors.CodeUnavailable, Message: "Git LFS took too long over " + what, Retry: true}
	}
	return &connectors.Error{Code: connectors.CodeUnavailable, Message: "Git LFS did not answer about " + what, Retry: true}
}

// batch asks how to send or fetch objects.
func (l *LFS) batch(ctx context.Context, operation string, ps []Pointer, what string) ([]lfsObject, error) {
	objects := make([]lfsObject, len(ps))
	for i, p := range ps {
		objects[i] = lfsObject{OID: p.SHA256, Size: p.Size}
	}
	body, _ := json.Marshal(map[string]any{"operation": operation, "transfers": []string{"basic"}, "hash_algo": "sha256", "objects": objects})
	raw, err := l.send(ctx, http.MethodPost, l.url, bytes.NewReader(body), int64(len(body)), map[string]string{"Accept": lfsMedia, "Content-Type": lfsMedia}, true, 4<<20, what)
	if err != nil {
		return nil, err
	}
	var out struct {
		Objects []lfsObject `json:"objects"`
	}
	if json.Unmarshal(raw, &out) != nil || len(out.Objects) != len(ps) {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the host has no Git LFS server that can be understood").NotRetryable()
	}
	return out.Objects, nil
}

func (l *LFS) send(ctx context.Context, method, url string, body io.Reader, size int64, header map[string]string, signed bool, most int64, what string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "Git LFS: %v", err)
	}
	req.ContentLength = size
	req.Header.Set("User-Agent", "axiom-git-connector")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	if signed && l.token != "" {
		req.SetBasicAuth(l.user, l.token)
	}
	resp, err := l.hc.Do(req)
	if ce := web.RefusedError("Git LFS", err); ce != nil {
		return nil, ce
	}
	if err != nil {
		return nil, lfsLost(ctx, what)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, most+1))
	if err != nil {
		return nil, lfsLost(ctx, what)
	}
	if resp.StatusCode >= 300 {
		var e lfsError
		_ = json.Unmarshal(raw, &e)
		return nil, lfsRefused(what, resp.StatusCode, e.Message)
	}
	return raw, nil
}

// Upload sends files that the server does not hold yet.
func (l *LFS) Upload(ctx context.Context, files []Write) error {
	ps, by := []Pointer{}, map[string]Write{}
	for _, f := range files {
		p := PointerTo(f.Data)
		if _, twice := by[p.SHA256]; !twice {
			ps, by[p.SHA256] = append(ps, p), f
		}
	}
	what := fmt.Sprintf("%d files", len(files))
	if len(files) == 1 {
		what = files[0].Path
	}
	objects, err := l.batch(ctx, "upload", ps, what)
	if err != nil {
		return err
	}
	for _, o := range objects { // all are asked about before any is sent
		if o.Error != nil {
			return lfsRefused(by[o.OID].Path, o.Error.Code, o.Error.Message)
		}
	}
	for _, o := range objects {
		f, ok := by[o.OID]
		up, wanted := o.Actions["upload"]
		if !ok || !wanted { // it is there already
			continue
		}
		header := map[string]string{"Content-Type": "application/octet-stream"}
		for k, v := range up.Header {
			header[k] = v
		}
		if _, err := l.send(ctx, http.MethodPut, up.Href, bytes.NewReader(f.Data), int64(len(f.Data)), header, false, 1<<20, f.Path); err != nil {
			return err
		}
		if verify, ok := o.Actions["verify"]; ok {
			body, _ := json.Marshal(Pointer{o.OID, o.Size}.object())
			header := map[string]string{"Accept": lfsMedia, "Content-Type": lfsMedia}
			for k, v := range verify.Header {
				header[k] = v
			}
			if _, err := l.send(ctx, http.MethodPost, verify.Href, bytes.NewReader(body), int64(len(body)), header, false, 1<<20, f.Path); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p Pointer) object() map[string]any { return map[string]any{"oid": p.SHA256, "size": p.Size} }

// Download fetches what a pointer names.
func (l *LFS) Download(ctx context.Context, p Pointer, path string) ([]byte, error) {
	objects, err := l.batch(ctx, "download", []Pointer{p}, path)
	if err != nil {
		return nil, err
	}
	o := objects[0]
	down, ok := o.Actions["download"]
	switch {
	case o.Error != nil && (o.Error.Code == http.StatusNotFound || o.Error.Code == http.StatusGone):
		return nil, p.Missing(path)
	case o.Error != nil:
		return nil, lfsRefused(path, o.Error.Code, o.Error.Message)
	case !ok:
		return nil, p.Missing(path)
	}
	data, err := l.send(ctx, http.MethodGet, down.Href, nil, 0, down.Header, false, MaxFileBytes, path)
	if err != nil {
		return nil, err
	}
	if PointerTo(data) != p {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "what Git LFS gave of %s is not what the repository names", path)
	}
	return data, nil
}

// Keep sends the files of a commit that are to be kept with Git LFS and
// leaves their pointers to be committed: before anything is, so storage
// that is used up leaves nothing half written.
func (l *LFS) Keep(ctx context.Context, writes []Write) error {
	var large []Write
	for _, w := range writes {
		if w.LFS {
			large = append(large, w)
		}
	}
	if len(large) == 0 {
		return nil
	}
	if l == nil {
		return connectors.Errorf(connectors.CodeNotSupported, "this connection reaches no Git LFS server: connect the repository over HTTPS or through its host")
	}
	if err := l.Upload(ctx, large); err != nil {
		return err
	}
	for i, w := range writes {
		if w.LFS {
			writes[i].Data = PointerTo(w.Data).Bytes()
		}
	}
	return nil
}

// Attribute is the line of .gitattributes that keeps a path with Git LFS.
func Attribute(path string) string {
	return strings.ReplaceAll(path, " ", "[[:space:]]") + " filter=lfs diff=lfs merge=lfs -text"
}

// MovingFiles is how long a call that may carry large files waits, in
// place of the dispatcher's own time.
const MovingFiles = 10 * time.Minute
