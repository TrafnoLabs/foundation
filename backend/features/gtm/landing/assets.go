package gtmlanding

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/text/landinghtml"
	"github.com/gin-gonic/gin"
)

// EntityAsset is an uploaded image of the tenant's marketing (forge
// 62f-5), named by a section's image as asset:<id>.
const EntityAsset = "gtmAsset"

// AssetField is the gtmAsset field holding the image file.
const AssetField = "file"

// MaxAssetBytes is the largest image served.
const MaxAssetBytes = 5 << 20

// ImageTypes are the content types an uploaded image may have: never
// SVG, which may hold scripts.
var ImageTypes = []string{"image/png", "image/jpeg", "image/webp", "image/gif"}

// Asset is an uploaded image's file.
type Asset struct {
	File        string `json:"id"`
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	ContentType string `json:"contentType"`
}

// Image reports whether the file is an image a page may show.
func (a Asset) Image() bool {
	return a.File != "" && a.Size <= MaxAssetBytes && slices.Contains(ImageTypes, strings.ToLower(a.ContentType))
}

// AssetsFunc gives the uploaded images a page names that exist and are
// images, by id.
type AssetsFunc func(ctx context.Context, tenant uint64, ids []string) map[string]Asset

// ReadAssets reads the gtmAssets ids name as the service principal,
// keeping those whose file is an image a page may show.
func ReadAssets(ctx context.Context, d data.Deps, tenant uint64, ids []string) map[string]Asset {
	if d.Projections == nil || len(ids) == 0 {
		return nil
	}
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}
	out := map[string]Asset{}
	for _, id := range ids {
		r, _, err := data.Get(args, d, EntityAsset, id)
		if err != nil || len(r) == 0 {
			continue
		}
		var a Asset
		if json.Unmarshal(r[AssetField], &a) != nil || !a.Image() {
			continue
		}
		out[id] = a
	}
	return out
}

// PreviewURLs are the addresses a designer's preview draws uploaded
// images from: the records' own file route, which needs a session.
func PreviewURLs(as map[string]Asset) map[string]string {
	out := map[string]string{}
	for id, a := range as {
		out[id] = recordsfiles.URL(EntityAsset, id, AssetField, a.File)
	}
	return out
}

// PublicURLs are the addresses a published page draws its uploaded
// images from: /p/<tenant>/<slug>/i/<id> under the public address.
func PublicURLs(base string, tenant uint64, slug string, as map[string]Asset) map[string]string {
	out := map[string]string{}
	for id := range as {
		out[id] = URL(base, tenant, slug) + "/i/" + id
	}
	return out
}

// Opener reads a stored file (records/files.Store.Open).
type Opener func(ctx context.Context, tenant uint64, id string) (io.ReadCloser, records.FileRef, bool, error)

// image serves an uploaded image of a published page (forge 62f-5): only
// one its published copy names, as an image type, with its own content
// type, nosniff and no scripts; anything else is not found.
func (s *Server) image(c *gin.Context) {
	d := s.Deps()
	ctx := c.Request.Context()
	tenant, err := strconv.ParseUint(c.Param("tenant"), 10, 64)
	slug, id := c.Param("slug"), c.Param("asset")
	if err != nil || tenant == 0 || !ValidSlug(slug) || landinghtml.AssetID(landinghtml.AssetPrefix+id) != id || d.Files == nil {
		c.Status(http.StatusNotFound)
		return
	}
	if !s.allow(c, d, tenant) {
		return
	}
	_, p, ok := Find(ctx, d, tenant, slug)
	if !ok || !slices.Contains(landinghtml.Assets(p.Sections), id) {
		c.Status(http.StatusNotFound)
		return
	}
	ServeAsset(c, d.Records, d.Files, tenant, id)
}

// ServeAsset answers with one uploaded image that the caller has checked a
// published page names (a shop's front page does too, forge 74a-2).
func ServeAsset(c *gin.Context, d data.Deps, files Opener, tenant uint64, id string) {
	ctx := c.Request.Context()
	a, ok := ReadAssets(ctx, d, tenant, []string{id})[id]
	if !ok {
		c.Status(http.StatusNotFound)
		return
	}
	rc, ref, ok, err := files(ctx, tenant, a.File)
	if err != nil || !ok {
		c.Status(http.StatusNotFound)
		return
	}
	defer rc.Close()
	ct := strings.ToLower(ref.ContentType)
	if !slices.Contains(ImageTypes, ct) || ref.Size > MaxAssetBytes {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Content-Type", ct)
	c.Header("Content-Length", strconv.FormatInt(ref.Size, 10))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	c.Header("Cache-Control", "public, max-age=3600")
	c.Status(http.StatusOK)
	_, _ = io.Copy(c.Writer, io.LimitReader(rc, MaxAssetBytes))
}
