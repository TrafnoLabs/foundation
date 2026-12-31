package drive

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/records"
)

// BaseURL is the Google Drive API's.
const BaseURL = "https://www.googleapis.com/drive/v3"

// GoogleDocType is the media type of a Google document in Drive.
const GoogleDocType = "application/vnd.google-apps.document"

// Store keeps an export as a file the caller uploaded: the records' file
// store.
type Store interface {
	Put(ctx context.Context, tenant, user uint64, name, contentType string, r io.Reader, max int64) (records.FileRef, error)
}

// Options are for tests and wiring: HTTP the client, Base the API's
// address (BaseURL when empty), Files the store an export goes to, read
// when a call comes.
type Options struct {
	HTTP  *http.Client
	Base  string
	Files func() Store
}

// Settings are what a connection resolves to: the sign-in's access token.
type Settings struct {
	AccessToken string `json:"accessToken"`
	ExpiresAt   string `json:"expiresAt"`
}

// File is a document as list gives it.
type File struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Modified string `json:"modified"`
}

// ListResult is list's result.
type ListResult struct {
	Files  []File `json:"files"`
	Cursor string `json:"cursor"`
}

// Exported is exportDocx's result.
type Exported struct {
	File     records.FileRef `json:"file"`
	Name     string          `json:"name"`
	Modified string          `json:"modified,omitempty"`
}

// Impl is the adapter implementation.
func Impl(o Options) adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(_ adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		var st Settings
		if len(conn.Settings) > 0 {
			if err := json.Unmarshal(conn.Settings, &st); err != nil {
				return nil, connectors.Errorf(connectors.CodeInvalid, "the connection's settings are not valid: %v", err)
			}
		}
		if st.AccessToken == "" {
			return nil, connectors.Errorf(connectors.CodeAuth, "the connection is not signed in to Google: sign in on its form")
		}
		hc := o.HTTP
		if hc == nil {
			hc = &http.Client{Timeout: 60 * time.Second}
		}
		base := strings.TrimRight(o.Base, "/")
		if base == "" {
			base = BaseURL
		}
		return &session{o: o, base: base, token: st.AccessToken, hc: hc}, nil
	}}
}

type session struct {
	o     Options
	base  string
	token string
	hc    *http.Client
	keys  string // the resource keys of older links, as Drive's header has them
}

func (*session) Close() error { return nil }

func (s *session) Call(ctx adapter.Context, op string, raw json.RawMessage) (json.RawMessage, error) {
	switch op {
	case "check":
		var about struct {
			User struct {
				Email string `json:"emailAddress"`
			} `json:"user"`
		}
		if err := s.getJSON(ctx, "/about?fields=user(emailAddress)", &about); err != nil {
			return nil, err
		}
		return json.Marshal(map[string]any{"ok": true, "account": about.User.Email})
	case "list":
		var a struct {
			Query  string `json:"query"`
			Cursor string `json:"cursor"`
			Limit  int    `json:"limit"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the arguments are not list's: %v", err)
		}
		out, err := s.list(ctx, a.Query, a.Cursor, a.Limit)
		if err != nil {
			return nil, err
		}
		return json.Marshal(out)
	case "exportDocx":
		var a struct {
			FileID string `json:"fileId"`
		}
		if err := json.Unmarshal(raw, &a); err != nil || strings.TrimSpace(a.FileID) == "" {
			return nil, connectors.Errorf(connectors.CodeInvalid, "exportDocx needs the document's fileId")
		}
		out, err := s.export(ctx, a.FileID)
		if err != nil {
			return nil, err
		}
		return json.Marshal(out)
	case "listFolder":
		var a struct {
			Folder string `json:"folder"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the arguments are not listFolder's: %v", err)
		}
		out, err := s.folder(ctx, a.Folder)
		if err != nil {
			return nil, err
		}
		return json.Marshal(out)
	case "download":
		var a struct {
			FileID string `json:"fileId"`
		}
		if err := json.Unmarshal(raw, &a); err != nil || strings.TrimSpace(a.FileID) == "" {
			return nil, connectors.Errorf(connectors.CodeInvalid, "download needs the file's fileId")
		}
		out, err := s.download(ctx, a.FileID)
		if err != nil {
			return nil, err
		}
		return json.Marshal(out)
	}
	return nil, connectors.Errorf(connectors.CodeNotSupported, "docs.google has no operation %q", op)
}

func (s *session) list(ctx adapter.Context, query, cursor string, limit int) (ListResult, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	q := "mimeType = '" + GoogleDocType + "' and trashed = false"
	if t := strings.TrimSpace(query); t != "" {
		q += " and name contains '" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(t) + "'"
	}
	v := url.Values{}
	v.Set("q", q)
	v.Set("orderBy", "modifiedTime desc")
	v.Set("pageSize", strconv.Itoa(limit))
	v.Set("fields", "nextPageToken,files(id,name,modifiedTime)")
	if cursor != "" {
		v.Set("pageToken", cursor)
	}
	var page struct {
		Next  string `json:"nextPageToken"`
		Files []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Modified string `json:"modifiedTime"`
		} `json:"files"`
	}
	if err := s.getJSON(ctx, "/files?"+v.Encode(), &page); err != nil {
		return ListResult{}, err
	}
	out := ListResult{Files: []File{}, Cursor: page.Next}
	for _, f := range page.Files {
		out.Files = append(out.Files, File{ID: f.ID, Name: f.Name, Modified: f.Modified})
	}
	return out, nil
}

func (s *session) export(ctx adapter.Context, id string) (Exported, error) {
	if s.o.Files == nil || s.o.Files() == nil {
		return Exported{}, connectors.Errorf(connectors.CodeUnavailable, "there is no file store to keep the export in")
	}
	var meta struct {
		Name     string `json:"name"`
		MimeType string `json:"mimeType"`
		Modified string `json:"modifiedTime"`
	}
	if err := s.getJSON(ctx, "/files/"+url.PathEscape(id)+"?fields=name,mimeType,modifiedTime", &meta); err != nil {
		return Exported{}, err
	}
	if meta.MimeType != GoogleDocType {
		return Exported{}, connectors.Errorf(connectors.CodeInvalid, "%q is not a Google document", meta.Name)
	}
	name := strings.TrimSpace(meta.Name)
	if name == "" {
		name = "Untitled document"
	}
	ref, err := s.keep(ctx, "/files/"+url.PathEscape(id)+"/export?mimeType="+url.QueryEscape(DocxType), name+".docx", DocxType, MaxExportBytes)
	if err != nil {
		return Exported{}, err
	}
	return Exported{File: ref, Name: name, Modified: meta.Modified}, nil
}

// keep stores what a path answers as a file the caller uploaded.
func (s *session) keep(ctx adapter.Context, path, name, contentType string, limit int64) (records.FileRef, error) {
	res, err := s.do(ctx, path)
	if err != nil {
		return records.FileRef{}, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return records.FileRef{}, connectors.Errorf(connectors.CodeUnavailable, "%q was cut off: %v", name, err)
	}
	if int64(len(body)) > limit {
		return records.FileRef{}, connectors.Errorf(connectors.CodeInvalid, "%q is more than %d MB", name, limit>>20)
	}
	ref, err := s.o.Files().Put(ctx, ctx.Tenant(), ctx.Args.Principal.UserID, name, contentType, bytes.NewReader(body), limit)
	if err != nil {
		return records.FileRef{}, connectors.Errorf(connectors.CodeUnavailable, "%q cannot be stored: %v", name, err)
	}
	return ref, nil
}

func (s *session) getJSON(ctx adapter.Context, path string, out any) error {
	res, err := s.do(ctx, path)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out); err != nil {
		return connectors.Errorf(connectors.CodeUnavailable, "Drive's answer could not be read: %v", err)
	}
	return nil
}

// do sends a GET and returns a 2xx response, or the error its status
// means.
func (s *session) do(ctx adapter.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+path, nil)
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "%v", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	if s.keys != "" {
		req.Header.Set("X-Goog-Drive-Resource-Keys", s.keys)
	}
	res, err := s.hc.Do(req)
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "Drive cannot be reached: %v", err)
	}
	if res.StatusCode/100 == 2 {
		return res, nil
	}
	defer res.Body.Close()
	return nil, statusError(res)
}

// statusError is a Drive error response as a connector error: 401 auth,
// 404 not found, rate limits rateLimited, a file Drive cannot export
// invalid, 5xx unavailable.
func statusError(res *http.Response) error {
	var body struct {
		Error struct {
			Message string `json:"message"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&body)
	reason := ""
	if len(body.Error.Errors) > 0 {
		reason = body.Error.Errors[0].Reason
	}
	msg := body.Error.Message
	if msg == "" {
		msg = http.StatusText(res.StatusCode)
	}
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return connectors.Errorf(connectors.CodeAuth, "Google refused the sign-in (%s): sign in again", msg)
	case res.StatusCode == http.StatusTooManyRequests || reason == "rateLimitExceeded" || reason == "userRateLimitExceeded":
		return connectors.Errorf(connectors.CodeRateLimited, "Drive asks to slow down: %s", msg)
	case res.StatusCode == http.StatusNotFound:
		return connectors.Errorf(connectors.CodeNotFound, "there is no such document or folder in the drive, or this account may not open it")
	case reason == "exportSizeLimitExceeded":
		return connectors.Errorf(connectors.CodeInvalid, "the document exports to more than 10 MB")
	case res.StatusCode == http.StatusForbidden && reason == "insufficientPermissions":
		return connectors.Errorf(connectors.CodeAuth, "Google signed you in, but without permission to read your Drive: sign in again and tick the box about seeing and downloading your Google Drive files")
	case res.StatusCode == http.StatusForbidden && reason == "forbidden":
		return connectors.Errorf(connectors.CodeAuth, "the sign-in may not read this: %s", msg)
	case res.StatusCode/100 == 4:
		return connectors.Errorf(connectors.CodeInvalid, "Drive refused the request: %s", msg)
	}
	return connectors.Errorf(connectors.CodeUnavailable, "Drive failed (%s)", fmt.Sprint(res.StatusCode))
}
