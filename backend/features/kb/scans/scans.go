// Package scans has the scanned pages of PDFs in Volumes read by an AI model
// (forge 84c-2): what it may cost, a job for each page, and the graph the
// jobs run, whose words and model an administrator can change.
package scans

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/amounts"
	"github.com/SgtFlame/foundation/backend/features/ai/credits"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/usage"
)

var log = logging.In("scans").Tags("volume")

// GraphID is the graph that reads one page.
const GraphID = "kb-readScan"

const (
	attempts = 3
	// lanes is how many pages of one file are read at once
	lanes = 3
)

// Scanner prices scans and has them read.
type Scanner struct {
	Config func() config.Reader
	// Graph is GraphID as it is published for whoever asks.
	Graph func(features.ServiceArgs) (cognition.Graph, bool)
	// Price is what calls may cost whoever asks for them.
	Price   func(ctx context.Context, p features.Principal, m aisettings.Model, t aisettings.Tokens, calls int) (credits.Quote, error)
	Enqueue func(args features.ServiceArgs, r jobs.Request) error
}

// asks is what the graph's model call is set to.
type asks struct {
	Level           string `json:"level"`
	Model           string `json:"model"`
	MaxOutputTokens int    `json:"maxOutputTokens"`
	ThinkingBudget  *int   `json:"thinkingBudget"`
}

func (s Scanner) Quote(args features.ServiceArgs, class dataclass.Class, pictures []int) (volumeservice.ScanQuote, error) {
	var none volumeservice.ScanQuote
	r := s.Config()
	if r == nil {
		return none, errors.New("no settings to read")
	}
	g, ok := s.Graph(args)
	if !ok {
		return none, errors.New("the graph that reads scans is missing")
	}
	var a asks
	words := 0
	for _, n := range g.Nodes {
		words += len(n.Config) // the instructions, and more
		if n.Type == "llm.complete" {
			_ = json.Unmarshal(n.Config, &a)
		}
	}
	models, err := config.Read[aisettings.Models](r, args, aisettings.ModelsID)
	if err != nil {
		return none, err
	}
	levels, err := config.Read[aisettings.Levels](r, args, aisettings.LevelsID)
	if err != nil {
		return none, err
	}
	level, ok := levels.Find(a.Level)
	if !ok {
		level, _ = levels.Find("")
	}
	model, ok := models.ByID(cmp.Or(a.Model, level.ModelRef))
	if !ok {
		return volumeservice.ScanQuote{Code: "model_not_configured", Refused: "No AI model is set up to read scans with: an administrator chooses one under AI in Settings."}, nil
	}
	policy, err := aisettings.ReadPolicy(r, args)
	if err != nil {
		return none, err
	}
	model, _, refused := policy.Decide(models, model, dataclass.Of(class))
	if refused != nil {
		return volumeservice.ScanQuote{Code: "model_not_allowed", Refused: "Your organization's AI rules do not let " + cmp.Or(model.Title, model.ID) + " read what this Library holds."}, nil
	}
	q := volumeservice.ScanQuote{Model: cmp.Or(model.Title, model.ID)}
	if model.NoImages {
		q.Code, q.Refused = "model_lacks_images", q.Model+" cannot look at pictures: an administrator can choose another model for reading scans."
		return q, nil
	}
	in := chatservice.ChatInput{Provider: model.Provider, Model: model.Model, System: strings.Repeat(" ", words), ThinkingBudget: a.ThinkingBudget}
	if in.ThinkingBudget == nil {
		in.ThinkingBudget = level.ThinkingBudget
	}
	if most := cmp.Or(a.MaxOutputTokens, level.MaxOutputTokens); most > 0 {
		in.MaxTokens = &most
	}
	calls := map[int]int{}
	for _, n := range pictures {
		calls[n]++
	}
	var all credits.Quote
	one := int64(-1)
	for n, count := range calls {
		in.Messages = []chatservice.Message{{Role: chatservice.RoleUser, Images: make([]chatservice.Image, n)}}
		p, err := s.Price(args.Context(), args.Principal, model, usage.Most(model.Provider, in), count)
		if err != nil {
			return none, err
		}
		if each := p.Price / int64(count); one < 0 || each < one {
			one = each
		}
		all.Price, all.Credits, all.Left = all.Price+p.Price, p.Credits, p.Left
	}
	q.Most = amounts.Text(float64(all.Price)/1e6, all.Credits)
	if all.Credits && all.Left < one {
		q.Code, q.Refused = "ai_credits_out", "There are not enough AI credits left to read a page."
	}
	q.Short = all.Credits && all.Left < all.Price
	return q, nil
}

func (s Scanner) Read(args features.ServiceArgs, volume uint64, ask volumeservice.ScanAsk, hash string) error {
	for i, page := range ask.Pages {
		inputs, _ := json.Marshal(map[string]any{"volume": fmt.Sprint(volume), "ask": ask.ID, "page": page})
		if err := s.Enqueue(args, jobs.Request{ID: fmt.Sprintf("scan-%s-%d", ask.ID, page), Graph: GraphID, As: args.Principal.Ref(),
			Key: fmt.Sprintf("scan-%.16s-%d", hash, i%lanes), MaxAttempts: attempts, WallSeconds: 600, Inputs: inputs}); err != nil {
			return err
		}
	}
	return nil
}

// Follow has the scans that come to a Volume read, where someone turned that
// on for it, as that person, until ctx ends. Whether it is due is the
// service's to say.
func Follow(ctx context.Context, root string, events volumeservice.FileEvents, start func(ctx context.Context, by features.Principal, path kbservice.VolumePath) error) {
	due := make(chan string, 256)
	stop := events.Subscribe(func(e volumeservice.FileEvent) {
		if e.Op != volumeservice.FileRead || filepath.Ext(e.File) != ".pdf" {
			return
		}
		select {
		case due <- e.File:
		default:
			log.With("file", filepath.Base(e.File)).Warn(ctx, "too many files at once: a scan waits for a person to ask")
		}
	})
	go func() {
		defer stop()
		for {
			select {
			case <-ctx.Done():
				return
			case file := <-due:
				tenant, home, ok := kbservice.TenantOfFile(root, file)
				if !ok {
					continue
				}
				marker, ok := volumeservice.VolumeOf(home, filepath.Dir(file))
				if !ok || marker.Scans == nil {
					continue
				}
				rel, err := filepath.Rel(home, file)
				if err != nil {
					continue
				}
				folders := strings.Split(strings.TrimSuffix(filepath.ToSlash(rel), ".pdf"), "/")
				by := features.PrincipalRef{Kind: features.PrincipalUser, UserID: marker.Scans.By}.In(tenant)
				if err := start(ctx, authz.MarkGuest(ctx, by), *kbservice.NewVolumePath().Folder(folders...)); err != nil {
					log.With("volumeId", marker.ID).Warn(ctx, "a new scan could not be read by itself: %v", err)
				}
			}
		}
	}()
}
