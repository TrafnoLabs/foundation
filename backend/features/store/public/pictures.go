package storepublic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	gtmlanding "github.com/SgtFlame/foundation/backend/features/gtm/landing"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/text/picture"
	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"
)

// The longest sides a product's picture is served at.
const (
	sideSmall = 480
	sideLarge = 1200
)

// keepPictures is how long a resized picture is kept before it is made
// again; the original is the record's file.
const keepPictures = 30 * 24 * time.Hour

// picture serves one of a visible product's pictures, resized once for
// everybody and kept in the tenant's object store.
func (s *server) picture(c *gin.Context) {
	d := s.deps()
	v := s.reach(c, d, "image", 20, 200)
	if v == nil {
		return
	}
	side := sideLarge
	if w := c.Query("w"); w == strconv.Itoa(sideSmall) {
		side = sideSmall
	} else if w != "" {
		c.Status(http.StatusNotFound)
		return
	}
	var p product
	ok, err := one(v.shop, entityProduct, c.Param("product"), &p)
	if err != nil {
		trouble(c, err)
		return
	}
	file := c.Param("file")
	at := slices.IndexFunc(p.Images, func(f fileRef) bool { return f.ID == file })
	if !ok || !p.visible() || p.Shop != v.side || at < 0 || d.Files == nil {
		c.Status(http.StatusNotFound)
		return
	}
	b, kind, err := d.picture(c.Request.Context(), v.tenant, p.Images[at], side)
	switch {
	case errors.Is(err, picture.ErrDamaged), errors.Is(err, picture.ErrTooLarge), errors.Is(err, errGone):
		c.Status(http.StatusNotFound)
		return
	case err != nil:
		trouble(c, err)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	c.Header("Cache-Control", "public, max-age=86400")
	c.Data(http.StatusOK, kind, b)
}

var errGone = errors.New("the picture's file is gone")

func (d Deps) picture(ctx context.Context, tenant uint64, f fileRef, side int) ([]byte, string, error) {
	kept, key := d.pictures(ctx, tenant), fmt.Sprintf("%s-%d", f.ID, side)
	if kept != nil {
		if b, err := kept.GetBytes(ctx, key); err == nil {
			return b, "image/jpeg", nil
		}
	}
	rc, ref, ok, err := d.Files(ctx, tenant, f.ID)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return nil, "", errGone
	}
	defer rc.Close()
	raw, err := io.ReadAll(io.LimitReader(rc, picture.MaxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if d.Resize == nil {
		kind := strings.ToLower(ref.ContentType)
		if !slices.Contains(gtmlanding.ImageTypes, kind) || len(raw) > gtmlanding.MaxAssetBytes {
			return nil, "", picture.ErrTooLarge
		}
		return raw, kind, nil
	}
	b, err := d.Resize(ctx, raw, side)
	if err != nil {
		return nil, "", err
	}
	if kept != nil {
		// Two visitors may make the same one at once; either will do
		if _, err := kept.Put(ctx, jetstream.ObjectMeta{Name: key}, bytes.NewReader(b)); err != nil {
			log.Warn(ctx, "a shop's picture was not kept: %v", err)
		}
	}
	return b, "image/jpeg", nil
}

// pictures is where a tenant's resized pictures are kept, or nil when it
// cannot be had: a picture is then made each time.
func (d Deps) pictures(ctx context.Context, tenant uint64) jetstream.ObjectStore {
	if d.JetStream == nil || d.Resize == nil {
		return nil
	}
	js, err := d.JetStream(ctx, tenant)
	if err != nil {
		return nil
	}
	name := fmt.Sprintf("store_pictures_%d", tenant)
	o, err := js.ObjectStore(ctx, name)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		o, err = js.CreateObjectStore(ctx, natsd.Object(jetstream.ObjectStoreConfig{Bucket: name, TTL: keepPictures, Description: "A shop's pictures made small for its public pages, made again when gone (forge 74a-2)"}))
		if errors.Is(err, jetstream.ErrBucketExists) {
			o, err = js.ObjectStore(ctx, name)
		}
	}
	if err != nil {
		return nil
	}
	return o
}
