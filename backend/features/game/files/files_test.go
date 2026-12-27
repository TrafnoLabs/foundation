package gamefiles_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/nats-io/nats.go/jetstream"

	gamefiles "github.com/SgtFlame/foundation/backend/features/game/files"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
)

// The test's own binary is the child
func TestMain(m *testing.M) {
	if gamefiles.ChildRequested() {
		gamefiles.ServeChild()
	}
	os.Exit(m.Run())
}

// glb is a model of what says is in it and n bytes that it points into.
func glb(says string, n int) []byte {
	for len(says)%4 != 0 {
		says += " "
	}
	n += -n & 3
	var b bytes.Buffer
	for _, v := range []uint32{0x46546c67, 2, uint32(20 + len(says) + 8 + n), uint32(len(says)), 0x4e4f534a} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString(says)
	_ = binary.Write(&b, binary.LittleEndian, []uint32{uint32(n), 0x004e4942})
	b.Write(make([]byte, n))
	return b.Bytes()
}

const triangle = `{"asset":{"version":"2.0"},"nodes":[{"mesh":0}],"meshes":[{"primitives":[{"attributes":{"POSITION":0}}]}],"accessors":[{"count":3}],"buffers":[{"byteLength":36}],"bufferViews":[{"buffer":0,"byteLength":36}]}`

func picture(w, h int) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)))
	return b.Bytes()
}

func store(t *testing.T) gamefiles.Store {
	t.Helper()
	js := natsd.StartTest(t).JS()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return gamefiles.Store{JetStreamFor: func(context.Context, uint64) (jetstream.JetStream, error) { return js, nil }, Look: gamefiles.Child(exe)}
}

func TestKeepsAFileOnceByItsHash(t *testing.T) {
	s, ctx := store(t), context.Background()
	raw := glb(triangle, 36)
	a, err := s.Put(ctx, 1, bytes.NewReader(raw))
	if err != nil || a.Type != "glb" || a.Triangles != 1 || a.Size != int64(len(raw)) {
		t.Fatalf("put %+v, %v", a, err)
	}
	if b, err := s.Put(ctx, 1, bytes.NewReader(raw)); err != nil || b != a {
		t.Fatalf("again %+v, %v", b, err)
	}
	r, kept, ok, err := s.Open(ctx, 1, a.SHA256)
	if err != nil || !ok || kept.Type != "glb" {
		t.Fatalf("open %+v %v %v", kept, ok, err)
	}
	defer r.Close()
	if back, _ := io.ReadAll(r); !bytes.Equal(back, raw) {
		t.Error("the bytes that come back are others")
	}
	// Another tenant has none of it
	for tenant, hash := range map[uint64]string{2: a.SHA256, 1: strings.Repeat("ab", 32)} {
		if _, _, ok, err := s.Open(ctx, tenant, hash); ok || err != nil {
			t.Errorf("tenant %d, %s: %v %v", tenant, hash, ok, err)
		}
	}
}

func TestRefusesWhatAGameCannotUse(t *testing.T) {
	s := store(t)
	cut := glb(triangle, 36)
	for name, c := range map[string]struct {
		raw  []byte
		says string
	}{
		"nothing":             {nil, "the file is empty"},
		"text":                {[]byte("hello there"), "this is none of them"},
		"a page":              {[]byte("<!DOCTYPE html><script>1</script>"), "this is none of them"},
		"a drawing":           {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), "this is none of them"},
		"wide":                {picture(9000, 1), "a side is at most 8192"},
		"cut short":           {cut[:len(cut)-9], "the model is damaged"},
		"no mesh":             {glb(`{"nodes":[{}]}`, 0), "nothing in it to draw"},
		"compressed":          {glb(strings.Replace(triangle, `{"asset"`, `{"extensionsRequired":["KHR_draco_mesh_compression"],"asset"`, 1), 36), "export it without compression"},
		"elsewhere":           {glb(strings.Replace(triangle, `"byteLength":36}]`, `"uri":"https://example.org/a.bin","byteLength":36}]`, 1), 36), "in another file"},
		"a picture elsewhere": {glb(strings.Replace(triangle, `"nodes"`, `"images":[{"uri":"http://10.0.0.1/a.png"}],"nodes"`, 1), 36), "pictures are in other files"},
		"past its end":        {glb(strings.Replace(triangle, `"byteLength":36}],"bufferViews"`, `"byteLength":99999}],"bufferViews"`, 1), 36), "the model is damaged"},
		"in itself":           {glb(strings.Replace(triangle, `{"mesh":0}`, `{"mesh":0,"children":[0]}`, 1), 36), "the model is damaged"},
		"too much":            {glb(strings.Replace(triangle, `"count":3`, `"count":9000000`, 1), 36), "more than 2 million triangles"},
	} {
		var wrong *gamefiles.ErrWrong
		if _, err := s.Put(context.Background(), 1, bytes.NewReader(c.raw)); !errors.As(err, &wrong) || !strings.Contains(wrong.Message, c.says) {
			t.Errorf("%s: %v, want %q", name, err, c.says)
		}
	}
	ok, err := s.Put(context.Background(), 1, bytes.NewReader(picture(40, 30)))
	if got := fmt.Sprint(ok.Type, ok.Width, ok.Height); err != nil || got != "png40 30" {
		t.Errorf("a picture is %s, %v", got, err)
	}
	// a stream without an end is let go of once it is too long
	var wrong *gamefiles.ErrWrong
	if _, err := s.Put(context.Background(), 1, zeros{}); !errors.As(err, &wrong) || !strings.Contains(wrong.Message, "over 95 MB") {
		t.Errorf("without an end: %v", err)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { return len(p), nil }
