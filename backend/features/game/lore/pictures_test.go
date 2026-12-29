package gamelore_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/ai/images"
	"github.com/SgtFlame/foundation/backend/features/ai/providers"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
)

// brush stands in for the image service.
type brush struct {
	mu    sync.Mutex
	asked []providers.ImageInput
	say   func(time int) (providers.ImageOutput, error) // what it does in place of painting
	n     int
}

func painted(n int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 60, 80))
	for x := range 60 {
		for y := range 80 {
			img.Set(x, y, color.NRGBA{uint8(n * 40), uint8(x), uint8(y), 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func (b *brush) GenerateImages(_ context.Context, in providers.ImageInput) (providers.ImageOutput, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.asked = append(b.asked, in)
	if b.say != nil {
		return b.say(len(b.asked))
	}
	out := providers.ImageOutput{Model: "brush"}
	for range in.Count {
		b.n++
		out.Images = append(out.Images, providers.Image{Data: painted(b.n), ContentType: "image/png"})
	}
	return out, nil
}

// painter has the stand-in reached over the connector bus, as every image
// service is.
func (st *stack) painter(srv *natsd.Server) {
	st.brush = &brush{}
	st.made = recordsfiles.New(srv.JS())
	r := connectors.NewRegistry(st.reg, srv.JS())
	st.t.Cleanup(r.Close)
	st.cx = connectors.Deps{Registry: r, Dispatcher: &connectors.Dispatcher{NC: srv.Conn(), Registry: r, Timeout: 10 * time.Second}}
	nc, err := srv.Connect("adapter")
	if err != nil {
		st.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = adapter.Serve(ctx, nc, adapter.Options{Name: "images", Types: []connectors.Type{images.Type()}, Contracts: []connectors.Contract{images.Contract()},
			Impls: []adapter.Impl{images.Impl(func() images.Deps { return images.Deps{Images: st.brush, Files: st.made} })}})
		close(done)
	}()
	st.t.Cleanup(func() { cancel(); <-done; nc.Close() })
}

// copies are the files the image service left with the tenant.
func (st *stack) copies() int {
	js := st.p.JetStream()
	b, err := js.ObjectStore(context.Background(), recordsfiles.Bucket(1))
	if err != nil {
		return 0
	}
	all, err := b.List(context.Background())
	if err != nil && err != jetstream.ErrNoObjectsFound {
		st.t.Fatal(err)
	}
	return len(all)
}

const pics = "mill_pictures_mara"

func items(o obj) []obj {
	out := []obj{}
	for _, i := range o["items"].([]any) {
		out = append(out, i.(obj))
	}
	return out
}

// pictures are Mara's once ok says so.
func (st *stack) pictures(w *watch, ok func(o obj, items []obj) bool) (obj, []obj) {
	st.t.Helper()
	var out obj
	st.wait("the pictures", func() bool {
		w.mu.Lock()
		raw := w.raw
		w.mu.Unlock()
		var all map[string]obj
		_ = json.Unmarshal(raw, &all)
		out = all["mara"]
		return out != nil && ok(out, items(out))
	})
	return out, items(out)
}

func have(n int) func(obj, []obj) bool {
	return func(o obj, items []obj) bool {
		ask, _ := o["ask"].(obj)
		return len(items) == n && (ask == nil || ask["step"] != "making")
	}
}

// Four are made, three turned down, and what is said of the fourth makes
// another, which is chosen: the model is made and checked with it.
func TestPicturesBeforeAModel(t *testing.T) {
	st := newStack(t)
	st.looked()
	w, other := st.open(1, "game.pictures", obj{"game": "mill"}), st.open(2, "game.pictures", obj{"game": "mill"})
	q := st.must(1, "game.picture.prompt", obj{"game": "mill", "lore": "mara", "count": 4})
	prompt, _ := q["prompt"].(string)
	if q["model"] != "Brush 2" || q["each"] == q["all"] || q["refused"] != nil || !strings.Contains(prompt, "A red coat to the knee") || !strings.Contains(prompt, "She is deaf here.") || strings.Contains(prompt, "Voice") {
		t.Fatalf("%v", q)
	}
	if len(st.brush.asked)+len(st.model.makes)+len(st.model.checks) != 0 {
		t.Fatal("asking what it costs asked a model")
	}
	st.must(1, "game.picture.make", obj{"game": "mill", "lore": "mara", "count": 4, "prompt": prompt + "\nBy a window."})
	if _, err := st.call(1, "game.picture.make", obj{"game": "mill", "lore": "mara", "prompt": "x"}); err == nil {
		t.Fatal("two are asked for at once")
	}
	st.work("gameLookPicture")
	_, four := st.pictures(w, have(4))
	if in := st.brush.asked[0]; in.Count != 4 || in.AspectRatio != "3:4" || !strings.Contains(in.Prompt, "By a window.") || len(in.References) != 0 {
		t.Fatalf("%+v", in)
	}
	if n := st.copies(); n != 0 {
		t.Fatalf("%d files are left behind", n)
	}
	for _, p := range four[:3] {
		st.ok(1, "", "game.picture.mark", pics, obj{"id": p["id"], "state": "turned down"})
	}
	last := four[3]["id"]
	if _, err := st.call(1, "game.picture.make", obj{"game": "mill", "lore": "mara", "from": last, "prompt": "x"}); err == nil {
		t.Fatal("a change is asked for without saying which")
	}
	q = st.must(1, "game.picture.prompt", obj{"game": "mill", "lore": "mara", "from": last, "said": "the coat is too long"})
	if p := q["prompt"].(string); !strings.HasPrefix(p, "Change the picture that is given: the coat is too long") || !strings.Contains(p, "- One arm") {
		t.Fatalf("%s", p)
	}
	st.must(1, "game.picture.make", obj{"game": "mill", "lore": "mara", "from": last, "said": "the coat is too long", "prompt": q["prompt"]})
	st.work("gameLookPicture")
	_, five := st.pictures(w, have(5))
	if in := st.brush.asked[1]; len(in.References) != 1 || !bytes.Equal(in.References[0].Data, painted(4)) || in.Count != 1 {
		t.Fatalf("the picture to change is not shown: %d", len(in.References))
	}
	if five[3]["state"] != "turned down" || five[3]["said"] != "the coat is too long" || five[4]["from"] != last || st.copies() != 0 {
		t.Fatalf("%v", five[3:])
	}
	st.ok(1, "", "game.picture.mark", pics, obj{"id": five[0]["id"], "state": "chosen"})
	st.ok(1, "", "game.picture.mark", pics, obj{"id": five[4]["id"], "state": "chosen"})
	_, five = st.pictures(w, func(_ obj, i []obj) bool { return i[4]["state"] == "chosen" })
	if five[0]["state"] != "candidate" {
		t.Fatal("two are chosen")
	}
	st.pictures(other, func(o obj, i []obj) bool { return len(i) == 5 && i[4]["state"] == "chosen" && o["hidden"] == true })
	other.mu.Lock()
	if s := string(other.raw); strings.Contains(s, "coat") || strings.Contains(s, "window") {
		t.Fatalf("who may not read the story is shown\n%s", s)
	}
	other.mu.Unlock()

	// The model is made of it, and checked with it
	looks := st.open(1, "game.looks", obj{"game": "mill"})
	st.must(1, "game.look.make", obj{"game": "mill", "lore": "mara", "tries": 1})
	st.work("gameLookMake")
	if in := st.model.makes[0].Messages[0]; len(in.Images) != 1 || !strings.Contains(in.Content, "The first picture is how it is to look") || strings.Contains(in.Content, "shows it as it is") {
		t.Fatalf("%d pictures\n%s", len(in.Images), in.Content)
	}
	st.draw(looks, 1)
	st.work("gameLookReview")
	if in := st.model.checks[0].Messages[0]; len(in.Images) != 2 || !strings.Contains(in.Content, "There are two pictures") || in.Images[0].MIME != "image/jpeg" {
		t.Fatalf("%d pictures\n%s", len(in.Images), in.Content)
	}
}

// What was brought to look at only is given to nobody, whoever asks.
func TestForReferenceOnly(t *testing.T) {
	st := newStack(t)
	st.looked()
	w := st.open(1, "game.pictures", obj{"game": "mill"})
	bring := func(as uint64, whose string, raw []byte) (obj, error) {
		kept, err := st.files.Put(context.Background(), 1, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		return st.call(as, "game.picture.add", obj{"game": "mill", "lore": "mara", "file": kept.SHA256, "whose": whose})
	}
	if _, err := bring(1, "", painted(1)); err == nil {
		t.Fatal("nobody says whose it is")
	}
	if _, err := st.call(1, "game.picture.add", obj{"game": "mill", "lore": "mara", "file": strings.Repeat("0", 64), "whose": "ours"}); err == nil {
		t.Fatal("no file is brought")
	}
	ref, err := bring(1, "reference only", painted(1))
	if err != nil {
		t.Fatal(err)
	}
	if _, code := st.send(1, "", "game.picture.mark", pics, obj{"id": ref["id"], "state": "chosen"}); code != "reference_only" {
		t.Fatalf("it is chosen: %q", code)
	}
	change := obj{"game": "mill", "lore": "mara", "from": ref["id"], "said": "older", "prompt": "older"}
	for _, call := range []string{"game.picture.prompt", "game.picture.make"} {
		if _, err := st.call(1, call, change); err == nil || !strings.Contains(err.Error(), "reference only") {
			t.Fatalf("%s: %v", call, err)
		}
	}
	// Nor when the asking comes past the call
	st.ok(1, "", "game.picture.start", pics, obj{"game": "mill", "lore": "mara", "entry": "11", "ask": obj{"run": "sly", "prompt": "older", "count": 1, "from": ref["id"]}})
	st.work("gameLookPicture")
	st.pictures(w, func(o obj, _ []obj) bool { return o["ask"].(obj)["step"] == "failed" })
	if len(st.brush.asked) != 0 {
		t.Fatal("the image service was shown it")
	}
	// One of their own is chosen and removed as any other, by anybody who
	// may change the game, though the story is closed to them
	own, err := bring(2, "ours", painted(2))
	if err != nil {
		t.Fatal(err)
	}
	st.ok(2, "", "game.picture.mark", pics, obj{"id": own["id"], "state": "chosen"})
	if _, code := st.send(2, "", "game.picture.remove", pics, obj{"id": own["id"]}); code != "picture_kept" {
		t.Fatalf("a chosen one is removed: %q", code)
	}
	st.ok(1, "", "game.picture.mark", pics, obj{"id": ref["id"], "state": "turned down"})
	st.ok(1, "", "game.picture.remove", pics, obj{"id": ref["id"]})
	st.pictures(w, have(1))
}

// What the service refuses is said, what may pass is tried again, and nothing
// is asked that may not be or cannot be paid for.
func TestPicturesThatDoNotCome(t *testing.T) {
	st := newStack(t)
	st.looked()
	w := st.open(1, "game.pictures", obj{"game": "mill"})
	of := obj{"game": "mill", "lore": "mara", "prompt": "Mara"}
	why := func(want string) {
		t.Helper()
		o, _ := st.pictures(w, func(o obj, _ []obj) bool { a, _ := o["ask"].(obj); return a != nil && a["step"] == "failed" })
		if got, _ := o["ask"].(obj)["why"].(string); !strings.Contains(got, want) {
			t.Fatalf("why: %q", got)
		}
	}
	st.brush.say = func(int) (providers.ImageOutput, error) {
		return providers.ImageOutput{Refused: true, Reason: "SAFETY"}, nil
	}
	st.must(1, "game.picture.make", of)
	st.work("gameLookPicture")
	why("would not make this picture")
	if len(st.brush.asked) != 1 {
		t.Fatalf("a refusal is asked %d times", len(st.brush.asked))
	}
	st.brush.say = func(n int) (providers.ImageOutput, error) {
		return providers.ImageOutput{}, &providers.Error{Code: 503, Busy: true, Message: fmt.Sprintf("busy %d", n)}
	}
	st.must(1, "game.picture.make", of)
	st.work("gameLookPicture")
	why("Busy 4")
	st.brush.say = nil
	st.must(1, "game.picture.make", of)
	o, _ := st.pictures(w, func(o obj, _ []obj) bool { return o["ask"].(obj)["step"] == "making" })
	st.ok(1, "", "game.picture.stop", pics, obj{"run": o["ask"].(obj)["run"]})
	st.work("gameLookPicture")
	why("stopped")
	if len(st.brush.asked) != 4 {
		t.Fatal("what was stopped is made")
	}
	refused := func(what string, as uint64, want string) {
		t.Helper()
		if _, err := st.call(as, "game.picture.make", of); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", what, err)
		}
	}
	refused("who may not read the story", 2, "may not read")
	st.left = 10
	refused("no credits", 1, "not enough AI credits")
	st.left = -1
	st.cfg[aisettings.PolicyID] = `{"rules":[{"class":"internal","models":["m"]}]}`
	if q := st.must(1, "game.picture.prompt", of); !slices.Contains([]any{q["refused"]}, any("Your organization's AI rules do not let Brush 2 be told what a story says. You can bring a picture instead.")) {
		t.Fatalf("%v", q)
	}
	st.cfg[aisettings.PolicyID] = `{}`
	st.cfg[aisettings.ModelsID] = `{"models":[]}`
	refused("no model", 1, "No image model")
}
