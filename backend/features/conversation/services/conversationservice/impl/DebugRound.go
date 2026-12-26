package impl

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/conversation/services/conversationservice"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/usage"
	"gorm.io/gorm"
)

// maxDebugSteps caps the pin values an answer holds: a round of many tool
// calls keeps every message in every step, and an answer crosses NATS.
const maxDebugSteps = 4 << 20

// DebugRound reads what one of the principal's rounds did. The action is
// checked on the tenant, where a person's own conversations grant nothing.
func (s *service) DebugRound(args conversationservice.DebugRoundArgs) conversationservice.DebugRoundResponse {
	const action = "conversation.debug"
	tenant := authz.Tenant(args.Principal)
	if err := authz.Check(args.Context(), args.Principal, action, tenant).Err(action, tenant); err != nil {
		return conversationservice.DebugRoundResponse{Common: *args.Fail(authz.Status, err)}
	}
	failed := func(err error) conversationservice.DebugRoundResponse {
		return conversationservice.DebugRoundResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	var round conversation.Round
	err := s.owned(args.ServiceArgs).First(&round, args.RoundID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return conversationservice.DebugRoundResponse{Common: *args.Fail(http.StatusNotFound,
			log.Code("round_not_found").With("roundId", args.RoundID).New("you have no such round"))}
	}
	if err != nil {
		return failed(err)
	}
	if _, failed := s.find(args.ServiceArgs, round.ConversationID); failed != nil {
		return conversationservice.DebugRoundResponse{Common: *failed}
	}
	resp := conversationservice.DebugRoundResponse{Common: features.OK(), Round: round}
	// A new chain per query. The conversation is indexed in every table
	ofRound := func() *gorm.DB {
		return s.db.WithContext(args.Context()).Scopes(db.InTenant(args.Principal.TenantID)).
			Where("conversation_id = ? AND round_id = ?", round.ConversationID, round.ID)
	}
	if err := ofRound().Order("step, length(call_id), call_id").Find(&resp.ToolCalls).Error; err != nil {
		return failed(err)
	}
	if err := ofRound().Order("id").Find(&resp.Runs).Error; err != nil {
		return failed(err)
	}
	if len(resp.Runs) > 0 {
		ids := make([]uint64, len(resp.Runs))
		for i, r := range resp.Runs {
			ids[i] = r.ID
		}
		if err := s.db.WithContext(args.Context()).Scopes(db.InTenant(args.Principal.TenantID)).
			Where("run_id IN ?", ids).Order("run_id, seq").Find(&resp.Steps).Error; err != nil {
			return failed(err)
		}
		cutSteps(resp.Steps, maxDebugSteps)
	}
	var records []usage.Record
	if err := ofRound().Order("id").Find(&records).Error; err != nil {
		return failed(err)
	}
	var captured []uint64
	for _, r := range records {
		resp.Calls = append(resp.Calls, conversationservice.ModelCall{Record: r.Shown()})
		if r.Captured {
			captured = append(captured, r.ID)
		}
	}
	if len(captured) > 0 {
		var captures []usage.Capture
		if err := s.db.WithContext(args.Context()).Scopes(db.InTenant(args.Principal.TenantID)).
			Where("record_id IN ?", captured).Find(&captures).Error; err != nil {
			return failed(err)
		}
		for i := range resp.Calls {
			for j := range captures {
				if captures[j].RecordID == resp.Calls[i].Record.ID {
					resp.Calls[i].Capture = &captures[j]
				}
			}
		}
	}
	return resp
}

// cutSteps leaves out the values of the steps past limit bytes, the
// shortest kept whole wherever they are: where a run went stays readable.
// What is left out is marked as the engine marks a long value.
func cutSteps(steps []cognition.Step, limit int) {
	for i := range steps {
		for _, values := range []*string{&steps[i].Inputs, &steps[i].Outputs} {
			n := len(*values)
			if n <= 1024 {
				continue
			}
			if limit -= n; limit < 0 {
				*values = fmt.Sprintf(`{"values":{"$truncated":%d,"preview":""}}`, n)
			}
		}
	}
}
