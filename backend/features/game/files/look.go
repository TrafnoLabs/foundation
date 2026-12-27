// Package gamefiles keeps the models, pictures and sounds of games (forge
// 393j-1): a tenant's object store GAMEFILES_<tenant>, each file once under
// the hash of its bytes, however many games, branches and commits name it.
// What a game says of a file is its asset part (story.Asset).
package gamefiles

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // pictures a game may hold
	_ "image/png"
	"io"
	"slices"
	"strings"

	_ "golang.org/x/image/webp"

	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/records/files/kind"
)

// What a file may be, so that one cannot stop a browser that draws it.
const (
	MaxFile      = 95 << 20 // the servers in front take 100 MB
	maxPicture   = 8192     // a side, in pixels
	maxTriangles = 2_000_000
	maxNodes     = 20_000
	maxTold      = 32 << 20 // the part of a model that says what is in it
)

// About is what is known of a file once it was looked at.
type About struct {
	Type      string `json:"type"`                // glb, png, jpg, webp, ogg, mp3 or wav
	Width     int    `json:"width,omitempty"`     // a picture's
	Height    int    `json:"height,omitempty"`    // a picture's
	Triangles int    `json:"triangles,omitempty"` // a model's
}

var types = map[string]string{
	"image/png": "png", "image/jpeg": "jpg", "image/webp": "webp",
	"application/ogg": "ogg", "audio/ogg": "ogg", "audio/mpeg": "mp3", "audio/wave": "wav", "audio/wav": "wav",
}

// ContentType is what a type of file is served as.
func ContentType(typ string) string {
	switch typ {
	case "glb":
		return "model/gltf-binary"
	case "jpg":
		return "image/jpeg"
	case "png", "webp":
		return "image/" + typ
	case "mp3":
		return "audio/mpeg"
	case "ogg", "wav":
		return "audio/" + typ
	}
	return "application/octet-stream"
}

// Look says what a file is, from its bytes alone, and refuses one that a
// game cannot use. Its error is for whoever put the file in.
func Look(r io.ReadSeeker, size int64) (About, error) {
	head := make([]byte, kind.Head)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return About{}, errors.New("the file is empty")
	}
	head = head[:n]
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return About{}, err
	}
	if strings.HasPrefix(string(head), "glTF") {
		return lookModel(r, size)
	}
	a := About{Type: types[kind.Of("", head)]}
	if a.Type == "" && n > 2 && head[0] == 0xff && head[1]&0xe0 == 0xe0 {
		a.Type = "mp3" // one that begins with its sound, no title before it
	}
	switch story.AssetKind(a.Type) {
	case story.AssetPicture:
		c, _, err := image.DecodeConfig(r)
		if err != nil {
			return a, errors.New("the picture is damaged")
		}
		if a.Width, a.Height = c.Width, c.Height; max(c.Width, c.Height) > maxPicture {
			return a, fmt.Errorf("the picture is %d by %d pixels; a side is at most %d", c.Width, c.Height, maxPicture)
		}
		return a, nil
	case story.AssetSound:
		return a, nil
	}
	return a, errors.New("a game holds models (glb), pictures (png, jpg, webp) and sounds (ogg, mp3, wav), and this is none of them")
}

// drawn are what a model may need that the engine draws as it is. The rest
// (Draco, meshopt and KTX2) needs a decoder it does not have.
func drawn(extension string) bool {
	return strings.HasPrefix(extension, "KHR_materials_") || slices.Contains([]string{
		"KHR_texture_transform", "KHR_mesh_quantization", "KHR_lights_punctual", "EXT_texture_webp", "EXT_mesh_gpu_instancing",
	}, extension)
}

// told is what is read of what a model says of itself.
type told struct {
	Asset struct {
		Version string `json:"version"`
	} `json:"asset"`
	Needs []string `json:"extensionsRequired"`
	Nodes []struct {
		Children []int `json:"children"`
		Mesh     *int  `json:"mesh"`
	} `json:"nodes"`
	Buffers []struct {
		URI    string `json:"uri"`
		Length int64  `json:"byteLength"`
	} `json:"buffers"`
	Views []struct {
		Buffer int   `json:"buffer"`
		Offset int64 `json:"byteOffset"`
		Length int64 `json:"byteLength"`
	} `json:"bufferViews"`
	Accessors []struct {
		Count int `json:"count"`
	} `json:"accessors"`
	Images []struct {
		URI string `json:"uri"`
	} `json:"images"`
	Meshes []struct {
		Primitives []struct {
			Attributes map[string]int `json:"attributes"`
			Indices    *int           `json:"indices"`
		} `json:"primitives"`
	} `json:"meshes"`
}

var errDamaged = errors.New("the model is damaged: export it again as glTF binary (.glb)")

// lookModel reads what a glb says of itself: a header, a chunk of JSON and
// one of bytes the JSON points into.
func lookModel(r io.Reader, size int64) (About, error) {
	a := About{Type: "glb"}
	var h struct{ Magic, Version, Length, JSON, Kind uint32 }
	if err := binary.Read(r, binary.LittleEndian, &h); err != nil {
		return a, errDamaged
	}
	switch {
	case h.Version != 2:
		return a, fmt.Errorf("the model is glTF %d; export it as glTF 2.0", h.Version)
	case int64(h.Length) != size, h.Kind != 0x4e4f534a, int64(h.JSON) > size-20:
		return a, errDamaged
	case h.JSON > maxTold:
		return a, errors.New("the model is made of too many things to draw in a browser")
	}
	raw := make([]byte, h.JSON)
	if _, err := io.ReadFull(r, raw); err != nil {
		return a, errDamaged
	}
	var m told
	if err := json.Unmarshal(raw, &m); err != nil {
		return a, errDamaged
	}
	for _, e := range m.Needs {
		if !drawn(e) {
			return a, fmt.Errorf("the model needs %s, which the engine does not read: export it without compression", e)
		}
	}
	bytes := max(size-20-int64(h.JSON)-8, 0)
	for i, b := range m.Buffers {
		if b.URI != "" {
			return a, errors.New("the model keeps part of itself in another file: export it as one glb with everything in it")
		}
		if i > 0 || b.Length < 0 || b.Length > bytes {
			return a, errDamaged
		}
	}
	for _, v := range m.Views {
		if v.Buffer < 0 || v.Buffer >= len(m.Buffers) || v.Offset < 0 || v.Length < 0 || v.Offset > bytes-v.Length {
			return a, errDamaged
		}
	}
	for _, i := range m.Images {
		if i.URI != "" {
			return a, errors.New("the model's pictures are in other files: export it as one glb with everything in it")
		}
	}
	if len(m.Nodes) > maxNodes {
		return a, fmt.Errorf("the model has %d nodes; at most %d can be drawn", len(m.Nodes), maxNodes)
	}
	count := func(i int) int {
		if i < 0 || i >= len(m.Accessors) {
			return 0
		}
		return max(m.Accessors[i].Count, 0)
	}
	of := make([]int, len(m.Meshes)) // each mesh's triangles
	for i, mesh := range m.Meshes {
		for _, p := range mesh.Primitives {
			if p.Indices != nil {
				of[i] += min(count(*p.Indices), 1<<32) / 3
			} else if at, ok := p.Attributes["POSITION"]; ok {
				of[i] += min(count(at), 1<<32) / 3
			}
		}
	}
	for _, n := range m.Nodes {
		if n.Mesh == nil {
			continue
		}
		if *n.Mesh < 0 || *n.Mesh >= len(of) {
			return a, errDamaged
		}
		if a.Triangles += of[*n.Mesh]; a.Triangles > maxTriangles {
			return a, fmt.Errorf("the model has more than %d million triangles; make it simpler", maxTriangles/1_000_000)
		}
	}
	if a.Triangles == 0 {
		return a, errors.New("the model has nothing in it to draw")
	}
	return a, treeOf(m)
}

// treeOf refuses nodes within themselves, which a loader would follow for
// ever.
func treeOf(m told) error {
	seen := make([]int8, len(m.Nodes)) // 1 while its children are gone through, 2 after
	var walk func(i, deep int) error
	walk = func(i, deep int) error {
		if i < 0 || i >= len(seen) || seen[i] == 1 || deep > 1000 {
			return errDamaged
		}
		if seen[i] == 2 {
			return nil
		}
		seen[i] = 1
		for _, c := range m.Nodes[i].Children {
			if err := walk(c, deep+1); err != nil {
				return err
			}
		}
		seen[i] = 2
		return nil
	}
	for i := range m.Nodes {
		if err := walk(i, 0); err != nil {
			return err
		}
	}
	return nil
}
