package chatservice

import (
	"encoding/json"
	"testing"
)

func TestCheckImages(t *testing.T) {
	jpg := func(n int) Image {
		return Image{MIME: "image/jpeg", Data: append([]byte{0xff, 0xd8, 0xff}, make([]byte, n)...)}
	}
	msg := func(role Role, imgs ...Image) []Message { return []Message{{Role: role, Content: "x", Images: imgs}} }
	for name, m := range map[string][]Message{
		"too many":         msg(RoleUser, jpg(1), jpg(1), jpg(1), jpg(1), jpg(1)),
		"too large":        append(msg(RoleUser, jpg(MaxImageBytes/2)), msg(RoleUser, jpg(MaxImageBytes/2))...),
		"an assistant's":   msg(RoleAssistant, jpg(1)),
		"not what it says": msg(RoleUser, Image{MIME: "image/png", Data: jpg(9).Data}),
		"another kind":     msg(RoleUser, Image{MIME: "image/svg+xml", Data: []byte("<svg/>")}),
	} {
		if CheckImages(m) == nil {
			t.Errorf("%s is taken", name)
		}
	}
	if err := CheckImages(append(msg(RoleUser, jpg(9), jpg(9)), Message{Role: RoleAssistant, Content: "ok"})); err != nil {
		t.Error(err)
	}
	if b, err := json.Marshal(Pictures{jpg(7)}); err != nil || string(b) != `[{"bytes":10,"mime":"image/jpeg"}]` {
		t.Errorf("a trace would show %s %v", b, err)
	}
}
