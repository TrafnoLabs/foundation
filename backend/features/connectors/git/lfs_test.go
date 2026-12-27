package git

import "testing"

func TestPointer(t *testing.T) {
	p := PointerTo([]byte("a model"))
	if got, ok := ParsePointer(p.Bytes()); !ok || got != p {
		t.Fatalf("a pointer reads as %+v %v", got, ok)
	}
	for _, not := range []string{"", "a model", "version https://git-lfs.github.com/spec/v1\n", string(p.Bytes()[:60])} {
		if _, ok := ParsePointer([]byte(not)); ok {
			t.Errorf("%q reads as a pointer", not)
		}
	}
}

func TestAttributes(t *testing.T) {
	a := ReadAttributes("# mine\n* text=auto\n*.wav filter=lfs diff=lfs merge=lfs -text\nassets/small.wav -filter")
	for path, want := range map[string]bool{"assets/bell.wav": true, "assets/small.wav": false, "assets/pump.glb": false} {
		if a.LFS(path) != want {
			t.Errorf("%s: %v, want %v", path, a.LFS(path), want)
		}
	}
	was := a.String()
	a.KeepLFS("assets/pump.glb")
	if !a.LFS("assets/pump.glb") || a.LFS("assets/pump2.glb") || !a.LFS("assets/bell.wav") {
		t.Fatalf("after adding a line:\n%s", a)
	}
	a.Forget("assets/pump.glb")
	a.Forget("assets/bell.wav")
	if a.String() != was+"\n" {
		t.Fatalf("the rest of the file changed:\n%s", a)
	}
}
