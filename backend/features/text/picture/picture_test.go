package picture

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
)

// The test binary is its own child, as a server's is.
func TestMain(m *testing.M) {
	if ChildRequested() {
		ServeChild()
	}
	os.Exit(m.Run())
}

func TestResize(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 900, 300))
	for x := range 900 {
		for y := range 300 {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	for name, resize := range map[string]Resizer{"here": InProcess, "child": Child(os.Args[0])} {
		t.Run(name, func(t *testing.T) {
			for side, want := range map[int]image.Point{480: {X: 480, Y: 160}, 1200: {X: 900, Y: 300}} {
				out, err := resize(context.Background(), b.Bytes(), side)
				if err != nil {
					t.Fatal(err)
				}
				c, format, err := image.DecodeConfig(bytes.NewReader(out))
				if err != nil || format != "jpeg" || c.Width != want.X || c.Height != want.Y {
					t.Errorf("at %d: %s %dx%d %v, want %v", side, format, c.Width, c.Height, err, want)
				}
			}
			if _, err := resize(context.Background(), b.Bytes()[:200], 480); !errors.Is(err, ErrDamaged) {
				t.Errorf("a damaged picture: %v", err)
			}
			if _, err := resize(context.Background(), []byte("<svg onload=alert(1)>"), 480); !errors.Is(err, ErrDamaged) {
				t.Errorf("not a picture: %v", err)
			}
		})
	}
}
