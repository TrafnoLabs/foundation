package bookcover

import (
	"bytes"
	"errors"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDraw(t *testing.T) {
	for name, in := range map[string][3]string{
		"one word": {"Tidewater", "", "Anna Writer"}, "long": {"The Salt Road and Other Stories of the Winter Coast", "A novel in four parts", "Anna Writer and Jon Editor"},
		"no author": {"Low water", "", ""}, "no spaces": {strings.Repeat("abc", 60), "", "x"}, "nothing": {}, "Greek": {"Ο δρόμος του αλατιού", "", "Анна"},
	} {
		raw, err := Draw(in[0], in[1], in[2], "wine")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		img, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil || img.Bounds().Dx() != Width || img.Bounds().Dy() != Height || len(raw) > 1<<20 {
			t.Errorf("%s: %v, %d bytes", name, err, len(raw))
		}
		if dir := os.Getenv("COVERS_TO"); dir != "" { // to look at
			_ = os.WriteFile(filepath.Join(dir, strings.ReplaceAll(name, " ", "-")+".jpg"), raw, 0o600)
		}
	}
	if _, err := Draw("塩の道", "", "Anna", ""); !errors.Is(err, ErrLetters) {
		t.Errorf("letters the font lacks: %v", err)
	}
}
