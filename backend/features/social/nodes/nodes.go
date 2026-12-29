// Package socialnodes is social publishing's Cognition nodes (forge
// 62h-2c): Images for a post reads a post's images from Volumes, as the
// run's principal, into the shape post.create takes.
package socialnodes

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/social"
)

const source = "social"

// ImagesID is the Images for a post node's type id.
const ImagesID = "social.images"

// MaxImageBytes is the largest image the node reads; the network may take
// less, and refuses the post as invalid.
const MaxImageBytes = 16 << 20

// Contribute registers the nodes; root gives the knowledge base's root,
// where Volumes are, and may return "" (no Volumes).
func Contribute(reg *extensions.Registry, root func() string) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ImagesID, Source: source, Order: 967}, Title: "Images for a post", Category: "Social",
		Description: "Reads a post's images from Libraries (volumeFile values {volumeId, path}) as the run's principal, who must be allowed to read each Library, into the images social.publishing's post.create takes: {name, contentType, data (base64), alt}, with the descriptions given in order. PNG, JPEG, GIF and WebP only. Gives problem, and no images, when one cannot be read.",
		Example:     "Images for a post of a gtmSocialPost's images and alts, into Call connector social.publishing@1 post.create",
		Tags:        []string{"social", "images", "volumes", "publishing"},
		Kinds:       []string{livenodes.KindAction, livenodes.KindTrigger, cognition.KindFunction, cognition.KindAgent},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "files", Name: "Files", Type: "json", Optional: true, Description: "The images, as a list of volumeFile values {volumeId, path}"},
				{ID: "alts", Name: "Descriptions", Type: "json", Optional: true, Description: "Each image's description for people who cannot see it, in the same order"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("images", "Images", "json", "The images for post.create, [{name, contentType, data, alt}]; empty when there are none or one failed"),
				cognition.DataPin("problem", "Problem", "string", "Why an image cannot be read, or empty"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var files []docs.File
			var alts []string
			raw, _ := json.Marshal(in["files"])
			_ = json.Unmarshal(raw, &files)
			raw, _ = json.Marshal(in["alts"])
			_ = json.Unmarshal(raw, &alts)
			fail := func(format string, args ...any) (cognition.Values, string, error) {
				return cognition.Values{"images": []any{}, "problem": fmt.Sprintf(format, args...)}, "", nil
			}
			out := []social.Image{}
			r := ""
			if root != nil {
				r = root()
			}
			for i, f := range files {
				im, err := ReadImage(x.Context(), r, x.Principal, f)
				if err != nil {
					return fail("image %d%s", i+1, err)
				}
				alt := ""
				if i < len(alts) {
					alt = strings.TrimSpace(alts[i])
				}
				out = append(out, social.Image{Name: im.Name, ContentType: im.ContentType, Data: base64.StdEncoding.EncodeToString(im.Bytes), Alt: alt})
			}
			var images []any
			raw, _ = json.Marshal(out)
			_ = json.Unmarshal(raw, &images)
			return cognition.Values{"images": images, "problem": ""}, "", nil
		},
	})
	contributeShown(reg, root)
}
