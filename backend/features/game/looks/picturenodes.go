package gamelooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/images"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	gamefiles "github.com/SgtFlame/foundation/backend/features/game/files"
	gamelore "github.com/SgtFlame/foundation/backend/features/game/lore"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/records"
)

func contributePictureNodes(reg *extensions.Registry, deps func() Deps) {
	which := []cognition.Pin{
		cognition.DataPin("pictures", "Pictures", "string", "The record of the pictures, by its id"),
		cognition.DataPin("run", "Run", "string", "The asking the job is of")}
	then := cognition.ExecPin(cognition.Then, "")
	opt := func(id, name, typ, description string) cognition.Pin {
		return cognition.Pin{ID: id, Name: name, Type: typ, Optional: true, Description: description}
	}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "game.takePicture", Order: 1302, Source: source}, Title: "Take picture request", Category: "Games",
		Description: "Reads what pictures of how something of a game looks were asked for, as whoever asked: the prompt they saw, how many, and the picture to change if it is a change of one. Continues by Nothing to do when it was stopped, or when no AI may be told of the story any longer: then the asking ends with why. A picture that is for reference only is never given.",
		Example:     "Take picture request after On call, its Prompt, Count and Reference in Generate image",
		Tags:        []string{"game", "picture", "look"},
		Kinds:       []string{livenodes.KindAction}, External: true, Effects: true,
		Sample: cognition.Values{"prompt": "A flat-bottomed ferry", "count": 1.0, "aspectRatio": ratio, "reference": []any{}},
		Pins: cognition.Pins{In: append([]cognition.Pin{then}, which...),
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "Then"), cognition.ExecPin("done", "Nothing to do"),
				cognition.DataPin("prompt", "Prompt", "string", "What the picture is to show, as the person agreed to it"),
				cognition.DataPin("count", "Count", "number", "How many"),
				cognition.DataPin("aspectRatio", "Aspect ratio", "string", "Width to height"),
				cognition.DataPin("reference", "Reference", "json", "The picture to change, [{id}]; empty when it is a new one")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			d := deps()
			p, id, err := d.askedFor(x.ServiceArgs, in)
			if err != nil {
				return nil, "", err
			}
			none := cognition.Values{"prompt": "", "count": 0.0, "aspectRatio": "", "reference": []any{}}
			if p.Ask == nil {
				return none, "done", nil
			}
			over := func(why string) (cognition.Values, string, error) {
				return none, "done", d.arrive(x.ServiceArgs, id, p.Ask.Run, map[string]any{"why": why})
			}
			if _, err := gamelore.BriefOf(x.ServiceArgs, d.Lore, p.Game, p.Ask.Branch, p.Lore); err != nil {
				return over(sentence(err))
			}
			dataclass.Note(x.Context(), dataclass.Internal)
			refs := []any{}
			if p.Ask.From != "" {
				i := p.at(p.Ask.From)
				if i < 0 || p.Items[i].Whose == WhoseReference {
					return over("The picture it was to change is no longer here.")
				}
				raw, typ, err := d.bytesOf(x.ServiceArgs, p.Items[i].File, images.MaxImageBytes)
				if err != nil {
					return over(sentence(err))
				}
				f, err := d.Records().Put(x.Context(), x.Principal.TenantID, x.Principal.UserID, "picture."+typ, mimeOf(typ), bytes.NewReader(raw), images.MaxImageBytes)
				if err != nil {
					return nil, "", err
				}
				refs = append(refs, map[string]any{"id": f.ID})
			}
			return cognition.Values{"prompt": p.Ask.Prompt, "count": float64(p.Ask.Count), "aspectRatio": p.Ask.Ratio, "reference": refs}, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "game.keepPictures", Order: 1303, Source: source}, Title: "Keep pictures", Category: "Games",
		Description: "Keeps the pictures an image model made of how something of a game looks among the game's files, for a person to choose from, and takes the model's own files away. Given a Failure in place of them, the job tries again when that may help, and otherwise says why there is none.",
		Example:     "Keep pictures after Generate image, joined by Done and by Error",
		Tags:        []string{"game", "picture", "look"},
		Kinds:       []string{livenodes.KindAction}, External: true, Effects: true,
		Sample: cognition.Values{"kept": 1.0},
		Pins: cognition.Pins{In: append(append([]cognition.Pin{then}, which...),
			opt("files", "Files", "json", "The pictures, as Generate image gives them: [{id}]"),
			opt("model", "Model", "string", "What made them"),
			opt("failure", "Failure", "json", "Why there are none: {code, message, retryable}"),
			opt("reference", "Reference", "json", "The picture that was shown, [{id}], which is taken away too")),
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "Then"),
				cognition.DataPin("kept", "Kept", "number", "How many there are now")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			d := deps()
			p, id, err := d.askedFor(x.ServiceArgs, in)
			if err != nil {
				return nil, "", err
			}
			files := append(refsOf(in["files"]), refsOf(in["reference"])...)
			clean := func() {
				for _, f := range files {
					if err := d.Records().Delete(x.Context(), x.Principal.TenantID, f.ID); err != nil {
						log.Error(x.Context(), err, "a picture's first copy stays")
					}
				}
			}
			if p.Ask == nil {
				clean()
				return cognition.Values{"kept": 0.0}, cognition.Then, nil
			}
			with := map[string]any{}
			fail, _ := cognition.Get[map[string]any](in, "failure")
			kept := []string{}
			if code, _ := fail["code"].(string); code != "" {
				msg, _ := fail["message"].(string)
				if again, _ := fail["retryable"].(bool); again {
					if job, ok := jobs.InfoOf(x.Context()); ok && job.Attempt < attempts {
						clean()
						return nil, "", &jobs.Failure{Message: msg, Retryable: true}
					}
				}
				with["why"] = sentence(errors.New(msg))
				if code == connectors.CodeRefused {
					with["why"] = "The image service would not make this picture. Say it in other words, or bring one of your own."
				}
			}
			for _, f := range refsOf(in["files"]) {
				hash, err := d.keepFile(x.ServiceArgs, f.ID)
				if wrong := (*gamefiles.ErrWrong)(nil); errors.As(err, &wrong) {
					with["why"] = "What came is no picture a game can keep: " + wrong.Message + "."
					continue
				} else if err != nil {
					return nil, "", err
				}
				kept = append(kept, hash)
			}
			if len(kept) > 0 {
				with["files"], with["why"] = kept, ""
				with["model"], _ = cognition.Get[string](in, "model")
			} else if with["why"] == nil {
				with["why"] = "The image service sent no picture."
			}
			if err := d.arrive(x.ServiceArgs, id, p.Ask.Run, with); err != nil {
				return nil, "", err
			}
			clean()
			return cognition.Values{"kept": float64(len(kept))}, cognition.Then, nil
		},
	})
}

func refsOf(v any) []records.FileRef {
	var out []records.FileRef
	raw, _ := json.Marshal(v)
	_ = json.Unmarshal(raw, &out)
	return out
}

// askedFor is the asking a job is of; its Ask is nil once that is over.
func (d Deps) askedFor(args features.ServiceArgs, in cognition.Values) (Pictures, string, error) {
	id, _ := cognition.Get[string](in, "pictures")
	run, _ := cognition.Get[string](in, "run")
	if id == "" || run == "" {
		return Pictures{}, "", errors.New("pictures are named by their record and the asking")
	}
	p, err := d.pictures(args, id)
	if err != nil {
		return p, "", err
	}
	if !p.making() || p.Ask.Run != run || args.Principal.UserID != p.Ask.By {
		p.Ask = nil
	}
	return p, id, nil
}

func (d Deps) arrive(args features.ServiceArgs, id, run string, with map[string]any) error {
	with["run"] = run
	err := d.send(args, "game.picture.keep", id, "", "", with)
	if r := (*refusal)(nil); errors.As(err, &r) && r.code == "look_moved_on" {
		return nil
	}
	return err
}

// keepFile takes a file of the tenant's among the game's.
func (d Deps) keepFile(args features.ServiceArgs, id string) (string, error) {
	r, _, ok, err := d.Records().Open(args.Context(), args.Principal.TenantID, id)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", &gamefiles.ErrWrong{Message: "it is gone"}
	}
	defer r.Close()
	kept, err := d.Files().Put(args.Context(), args.Principal.TenantID, r)
	if err == nil && !isPicture(kept.Type) {
		err = &gamefiles.ErrWrong{Message: "it is a " + kept.Type}
	}
	return kept.SHA256, err
}

// bytesOf is a picture of the game's files, whole.
func (d Deps) bytesOf(args features.ServiceArgs, hash string, most int64) ([]byte, string, error) {
	r, kept, ok, err := d.Files().Open(args.Context(), args.Principal.TenantID, hash)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return nil, "", errors.New("the picture is gone")
	}
	defer r.Close()
	if !isPicture(kept.Type) || kept.Size > most {
		return nil, "", fmt.Errorf("the picture is over %d MB, or none", most>>20)
	}
	raw, err := io.ReadAll(io.LimitReader(r, most))
	return raw, kept.Type, err
}

func mimeOf(typ string) string {
	if typ == "jpg" {
		return "image/jpeg"
	}
	return "image/" + typ
}

// before is the picture that was agreed on and the model's four sides, as
// one call may be shown them.
func (d Deps) before(args features.ServiceArgs, chosen, sheet string) (chatservice.Pictures, error) {
	out := chatservice.Pictures{}
	room := maxPicture
	var four chatservice.Image
	if sheet != "" {
		p, err := d.picture(args, sheet)
		if err != nil {
			return nil, err
		}
		four, room = p, room-len(p.Data)
	}
	if chosen != "" {
		raw, _, err := d.bytesOf(args, chosen, gamefiles.MaxFile)
		if err != nil {
			return nil, err
		}
		if sheet != "" && room < 40_000 { // the four sides leave too little
			small, err := d.Resize(args.Context(), four.Data, 1024)
			if err != nil {
				return nil, err
			}
			four, room = chatservice.Image{MIME: "image/jpeg", Data: small}, maxPicture-len(small)
		}
		for _, side := range []int{1024, 768, 512, 384, 256} {
			small, err := d.Resize(args.Context(), raw, side)
			if err != nil {
				return nil, err
			}
			if len(small) <= room {
				out = append(out, chatservice.Image{MIME: "image/jpeg", Data: small})
				break
			}
		}
		if len(out) == 0 {
			return nil, errors.New("the picture cannot be made small enough for a model to look at")
		}
	}
	if sheet != "" {
		out = append(out, four)
	}
	return out, nil
}
