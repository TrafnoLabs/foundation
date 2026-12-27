package web

import (
	"context"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
)

const (
	// MaxPicture is the largest picture fetched.
	MaxPicture = 15 << 20
	// PictureGap is the least time between two pictures from one host.
	PictureGap = 300 * time.Millisecond
)

// pictureTypes are the media types a picture is fetched as.
var pictureTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true, "image/gif": true}

// Picture fetches one picture of somebody's own (forge 74e-1: a seller's
// listing pictures, at the addresses in their own export). Every address and
// redirect is checked as a page's is (Guard.go) and pictures take turns per
// host, but robots.txt is not asked: nothing is crawled, a person fetches
// what is theirs, once. The bytes are a stranger's: decode them only in a
// child process.
func (f *Fetcher) Picture(ctx context.Context, tenant uint64, raw string) (Response, *connectors.Error) {
	u, e := CheckURL(raw, f.Allow)
	if e != nil {
		return Response{}, e
	}
	first := u.String()
	for hop := 0; ; hop++ {
		if err := f.Store.Turn(ctx, tenant, u.Host, min(f.Gap, PictureGap)); err != nil {
			return Response{}, connectors.Errorf(connectors.CodeRateLimited, "%v", err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return Response{}, connectors.Errorf(connectors.CodeInvalid, "%v", err)
		}
		req.Header.Set("Accept", "image/jpeg,image/png,image/webp,image/gif")
		res, e := f.do(req, u)
		if e != nil {
			return Response{}, e
		}
		if res.StatusCode >= 300 && res.StatusCode < 400 && res.Header.Get("Location") != "" {
			res.Body.Close()
			if hop >= MaxRedirects {
				return Response{}, connectors.Errorf(connectors.CodeRefused, "%s redirects more than %d times", first, MaxRedirects)
			}
			next, err := u.Parse(res.Header.Get("Location"))
			if err != nil {
				return Response{}, connectors.Errorf(connectors.CodeRefused, "%s redirects to an address that cannot be read", u)
			}
			if u, e = CheckURL(next.String(), f.Allow); e != nil {
				return Response{}, connectors.Errorf(e.Code, "%s redirects to %s, which is not read: %s", first, next, e.Message)
			}
			continue
		}
		return picture(res, first, u)
	}
}

func picture(res *http.Response, first string, u *url.URL) (Response, *connectors.Error) {
	defer res.Body.Close()
	if e := refusedStatus(res, u); e != nil {
		return Response{}, e
	}
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if media = strings.ToLower(media); !pictureTypes[media] {
		return Response{}, connectors.Errorf(connectors.CodeRefused, "there is no JPEG, PNG, WebP or GIF picture at %s", first)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, MaxPicture+1))
	if err != nil {
		return Response{}, connectors.Errorf(connectors.CodeUnavailable, "%s could not be read: %v", u, short(err))
	}
	if len(b) > MaxPicture {
		return Response{}, connectors.Errorf(connectors.CodeRefused, "the picture at %s is larger than %d MB", first, MaxPicture>>20)
	}
	return Response{URL: first, FinalURL: u.String(), Status: res.StatusCode, ContentType: media, Body: b, FetchedAt: time.Now().UTC().Format(time.RFC3339)}, nil
}
