package story

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Keys are what a player has a key for, by name. The engine's own list,
// with the keys each comes with (frontend/engine/src/input/Keys.ts), is held
// to this one by its test.
var Keys = readKeys()

//go:embed keys.json
var keysFile []byte

func readKeys() []string {
	var k []string
	if err := json.Unmarshal(keysFile, &k); err != nil {
		panic("story: keys.json: " + err.Error())
	}
	return k
}

var keyNamed = regexp.MustCompile(`\{key\.([^{}"]*)\}`)

// checkKeys refuses a {key.…} in any text of a file that names nothing a
// player has a key for: it would be shown as it stands.
func checkKeys(file string, raw []byte) error {
	for _, m := range keyNamed.FindAllSubmatch(raw, -1) {
		if name := string(m[1]); !slices.Contains(Keys, name) {
			return fmt.Errorf("%s: there is no key for %q; {key.…} is one of %s", file, name, strings.Join(Keys, ", "))
		}
	}
	return nil
}
