package impl

import (
	"encoding/json"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"gorm.io/gorm"
)

// Update replaces what the user edits of an entry they may change,
// accepting it or clearing its review flag when asked, and indexes it again
// in the background.
func (s *service) Update(args chronicleservice.UpdateArgs) chronicleservice.EntryResponse {
	return s.save(args.ServiceArgs, change{id: args.ID, accept: args.Accept, reviewed: args.Reviewed, round: args.RoundID, conversation: args.ConversationID},
		func(chronicle.Entry) chronicleservice.EntryInput { return args.EntryInput })
}

// Change changes only what is given of an entry (forge 81b-1), so two
// people working on one do not undo each other.
func (s *service) Change(args chronicleservice.ChangeArgs) chronicleservice.EntryResponse {
	return s.save(args.ServiceArgs, change{id: args.ID, accept: args.Accept, reviewed: args.Reviewed, round: args.RoundID, conversation: args.ConversationID, partial: true, dry: args.DryRun},
		func(e chronicle.Entry) chronicleservice.EntryInput {
			in := chronicleservice.EntryInput{Type: e.Type, Title: e.Title, ShortSummary: e.ShortSummary, FullSummary: e.FullSummary,
				FullContext: e.FullContext, Fields: json.RawMessage(e.Fields), ParentID: e.ParentID, Scope: e.Scope}
			for to, from := range map[*string]*string{&in.Type: args.Type, &in.Title: args.Title, &in.ShortSummary: args.ShortSummary,
				&in.FullSummary: args.FullSummary, &in.FullContext: args.FullContext} {
				if from != nil {
					*to = *from
				}
			}
			if args.ParentID != nil {
				in.ParentID = *args.ParentID
			}
			if len(args.Fields) > 0 {
				fields := map[string]json.RawMessage{}
				_ = json.Unmarshal([]byte(e.Fields), &fields)
				for id, v := range args.Fields {
					if len(v) == 0 || string(v) == "null" {
						delete(fields, id)
					} else {
						fields[id] = v
					}
				}
				in.Fields, _ = json.Marshal(fields)
			}
			return in
		})
}

// change is how an entry is saved, whatever is changed of it.
type change struct {
	id                  uint64
	accept, reviewed    bool
	round, conversation uint64
	// partial makes a change someone else got in first be worked out
	// again from what they saved
	partial bool
	dry     bool // work out the entry and store nothing
}

func (s *service) save(args features.ServiceArgs, c change, input func(chronicle.Entry) chronicleservice.EntryInput) chronicleservice.EntryResponse {
	if failed := check(args, "chronicle.write", c.id); failed != nil {
		return chronicleservice.EntryResponse{Common: *failed}
	}
	var entry, before chronicle.Entry
	for try := 1; ; try++ {
		var failed *features.ServiceResponse
		if entry, failed = s.find(args, c.id); failed != nil {
			return chronicleservice.EntryResponse{Common: *failed}
		}
		before = entry
		in := input(entry)
		if failed := keptByApp(args, before.Type, in.Type); failed != nil {
			return chronicleservice.EntryResponse{Common: *failed}
		}
		if failed := s.apply(args, in, &entry); failed != nil {
			return chronicleservice.EntryResponse{Common: *failed}
		}
		if c.accept {
			entry.Status = chronicle.StatusActive
		}
		if c.reviewed {
			entry.Review = false
		}
		if c.dry {
			return chronicleservice.EntryResponse{Common: features.OK(), Entry: entry}
		}
		raced := false
		err := s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
			q := tx.Model(&chronicle.Entry{}).Where("id = ?", entry.ID)
			if c.partial {
				q = q.Where("updated_at = ?", before.UpdatedAt)
			}
			res := q.Select("*").Omit("id", "created_at", "facts", "indexed_hash").Updates(&entry)
			if res.Error != nil {
				return res.Error
			}
			if raced = c.partial && res.RowsAffected == 0; raced {
				return nil
			}
			if before.Scope != entry.Scope {
				if err := rescopeLinks(tx, entry); err != nil {
					return err
				}
			}
			if c.round == 0 || (before.ShortSummary == entry.ShortSummary && before.FullSummary == entry.FullSummary) {
				return nil
			}
			previous, _ := json.Marshal(map[string]string{"shortSummary": before.ShortSummary, "fullSummary": before.FullSummary})
			return tx.Create(&chronicle.EntryRound{Tenanted: entry.Tenanted, EntryID: entry.ID, RoundID: c.round, ConversationID: c.conversation,
				Action: chronicle.ActionUpdated, Previous: string(previous)}).Error
		})
		if err != nil {
			return chronicleservice.EntryResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
		}
		if !raced {
			break
		}
		if try == 5 {
			return chronicleservice.EntryResponse{Common: *args.Fail(http.StatusConflict, log.Code("entry_changed").New("someone else is changing this entry: try again"))}
		}
	}
	_, _ = chronicle.RefreshFacts(s.db.WithContext(args.Context()), &entry)
	s.refresh(args, entry.ID)
	s.changed(entry.TenantID, entry.ID, before.Scope, entry.Scope)
	return chronicleservice.EntryResponse{Common: features.OK(), Entry: entry}
}

// rescopeLinks keeps an entry's links with those who see both its ends,
// after it moved to another scope: a link to an entry it left behind goes.
func rescopeLinks(tx *gorm.DB, e chronicle.Entry) error {
	touching := func() *gorm.DB {
		return tx.Where("tenant_id = ? AND (from_id = ? OR to_id = ?)", e.TenantID, e.ID, e.ID)
	}
	together := tx.Model(&chronicle.Entry{}).Select("id").Where("tenant_id = ? AND scope = ?", e.TenantID, e.Scope)
	if err := touching().Where("NOT (from_id IN (?) AND to_id IN (?))", together, together).Delete(&chronicle.EntryLink{}).Error; err != nil {
		return err
	}
	return touching().Model(&chronicle.EntryLink{}).UpdateColumn("scope", e.Scope).Error
}
