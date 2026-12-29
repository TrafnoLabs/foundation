package kbnodes

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

// MakeVolumeID is Make Volume's node type id (forge 81c-1).
const MakeVolumeID = "kb.makeVolume"

// ContributeMakeVolume registers Make Volume over the Volume service.
func ContributeMakeVolume(reg *extensions.Registry, volumes func() volumeservice.Service) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: MakeVolumeID, Source: source, Order: 477}, Title: "Make Library", Category: "Files and Notes",
		Description: "Makes a new Library as the run's principal, for what an app keeps apart: a folder named for Name under Folder (made when it is not there), or with a number after it when there is one of that name already. Closed to AI makes it one no model is ever given a word of. Failed carries why not, for someone who may not make Libraries.",
		Example:     "Make Library The Salt Road in Books, for a new book",
		Tags:        []string{"knowledge", "volume", "folder", "create", "kb"},
		Kinds:       []string{livenodes.KindAction, livenodes.KindTrigger, uinodes.KindHandler, cognition.KindFunction},
		Effects:     true, External: true,
		Sample:      cognition.Values{"volume": "720575940379279361", "path": "Books/The Salt Road", "message": ""},
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.ExecPin(cognition.Then, "Then"),
			cognition.DataPin("name", "Name", "string", "What it is for, such as a book's title"),
			{ID: "folder", Name: "Folder", Type: "string", Optional: true, Description: "The folder it goes in, such as Books; the top when empty"},
			{ID: "closed", Name: "Closed to AI", Type: "bool", Optional: true, Description: "Whether it is closed to AI from the start"},
		}, Out: []cognition.Pin{
			cognition.ExecPin(cognition.Then, "Then"),
			cognition.ExecPin("failed", "Failed"),
			cognition.DataPin("volume", "Library", "string", "Its id"),
			cognition.DataPin("path", "Path", "string", "Where it is"),
			cognition.DataPin("message", "Message", "string", "Why it was not made"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			name, _ := cognition.Get[string](in, "name")
			folder, _ := cognition.Get[string](in, "folder")
			closed, _ := cognition.Get[bool](in, "closed")
			id, path, err := MakeVolume(x.ServiceArgs, volumes(), folder, name, closed)
			if err != nil {
				return cognition.Values{"volume": "", "path": "", "message": err.Error()}, "failed", nil
			}
			return cognition.Values{"volume": strconv.FormatUint(id, 10), "path": path, "message": ""}, cognition.Then, nil
		},
	})
}

// MakeVolume makes a Volume named for name in a folder of the caller's
// knowledge base, closed to AI from the start or not.
func MakeVolume(args features.ServiceArgs, volumes volumeservice.Service, folder, name string, closed bool) (uint64, string, error) {
	if volumes == nil {
		return 0, "", errors.New("there are no Libraries here")
	}
	var base []string
	if folder = FolderName(folder); folder != "" {
		base = []string{folder}
		made := volumes.MakeFolder(volumeservice.MakeFolderArgs{ServiceArgs: args, Path: *kbservice.NewVolumePath().Folder(base...)})
		if made.Common.Code >= 300 && made.Common.Code != http.StatusConflict {
			return 0, "", errors.New(made.Common.Message)
		}
	}
	if name = FolderName(name); name == "" {
		name = "Untitled"
	}
	const most = 1000
	for n := 1; n <= most; n++ {
		path := append(append([]string{}, base...), name)
		if n > 1 {
			path[len(path)-1] = fmt.Sprintf("%s %d", name, n)
		}
		at := *kbservice.NewVolumePath().Folder(path...)
		made := volumes.MakeFolder(volumeservice.MakeFolderArgs{ServiceArgs: args, Path: at})
		if made.Common.Code == http.StatusConflict {
			continue
		}
		if made.Common.Code >= 300 {
			return 0, "", errors.New(made.Common.Message)
		}
		vol := volumes.CreateVolume(volumeservice.CreateVolumeArgs{ServiceArgs: args, Path: at})
		if vol.Common.Code >= 300 {
			return 0, "", errors.New(vol.Common.Message)
		}
		if closed {
			if shut := volumes.SetClosed(volumeservice.SetClosedArgs{ServiceArgs: args, VolumeID: vol.VolumeID, Closed: true}); shut.Common.Code >= 300 {
				return 0, "", errors.New(shut.Common.Message)
			}
		}
		return vol.VolumeID, strings.Join(path, "/"), nil
	}
	return 0, "", fmt.Errorf("there are %d folders named %q already", most, name)
}

// FolderName is a title as a folder's name: without what a path or the
// knowledge base gives a meaning, and no longer than most file systems let
// it be.
func FolderName(title string) string {
	var b strings.Builder
	for _, r := range title {
		switch {
		case strings.ContainsRune(`./\:*?"<>|`, r) || unicode.IsControl(r):
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	name := strings.Join(strings.Fields(b.String()), " ")
	for len(name) > 120 {
		r := []rune(name)
		name = strings.TrimSpace(string(r[:len(r)-1]))
	}
	return name
}
