package story

import (
	"strings"
	"testing"
)

func TestKeysInTexts(t *testing.T) {
	if err := checkKeys("steps/a.json", []byte(`{"how":"Press {key.herbal} or {day}"}`)); err != nil {
		t.Error(err)
	}
	err := checkKeys("steps/a.json", []byte(`{"how":"Press {key.broom}"}`))
	if err == nil || !strings.Contains(err.Error(), `no key for "broom"`) || !strings.Contains(err.Error(), "steps/a.json") {
		t.Errorf("an unknown key: %v", err)
	}
	step, _ := KindOf("step")
	if _, err := step.Read("a", []byte(`{"id":"a","title":"A","how":"Press {key.broom}"}`)); err == nil {
		t.Error("a file that names it was read")
	}
}
