package impl

import (
	"context"
	"errors"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/conversation/services/conversationservice"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"gorm.io/gorm"
)

// Feedback stores the verdict on one of the principal's rounds and moves
// its segments' counts from the previous verdict to the new one, in one
// transaction, then tells the round followers.
func (s *service) Feedback(args conversationservice.FeedbackArgs) conversationservice.FeedbackResponse {
	if failed := check(args.ServiceArgs, "conversation.write", 0); failed != nil {
		return conversationservice.FeedbackResponse{Common: *failed}
	}
	if !args.Feedback.Valid() {
		return conversationservice.FeedbackResponse{Common: *args.Fail(http.StatusBadRequest,
			log.Code("bad_feedback").Errorf("feedback %q is not one of up, down, ignore or empty", args.Feedback))}
	}
	round, from, err := s.judge(args.ServiceArgs, args.RoundID, args.Feedback)
	switch {
	case errors.Is(err, errNotFound):
		return conversationservice.FeedbackResponse{Common: *args.Fail(http.StatusNotFound,
			log.Code("round_not_found").With("roundId", args.RoundID).New("there is no such round"))}
	case err != nil:
		return conversationservice.FeedbackResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	if from != args.Feedback && round.Grounded == "" {
		for _, f := range conversation.RoundFollowers.All(s.registry) {
			if f.Feedback != nil {
				f.Feedback(args.ServiceArgs, round, from, args.Feedback)
			}
		}
	}
	return conversationservice.FeedbackResponse{Common: features.OK(), Round: round}
}

var errNotFound = errors.New("not found")

// judge stores a verdict on one of the principal's rounds and moves its
// segments' counts, in one transaction. It gives the round as it now is and
// the verdict it had.
func (s *service) judge(args features.ServiceArgs, id uint64, to retrieval.Feedback) (round conversation.Round, from retrieval.Feedback, err error) {
	err = s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		q := tx.Where("tenant_id = ? AND owner_id = ?", args.Principal.TenantID, args.Principal.UserID)
		if err := q.First(&round, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errNotFound
			}
			return err
		}
		from = retrieval.Feedback(round.Feedback)
		if from == to {
			return nil
		}
		var segments []retrieval.RoundSegment
		if err := tx.Where("tenant_id = ? AND round_id = ?", args.Principal.TenantID, round.ID).Find(&segments).Error; err != nil {
			return err
		}
		if round.Grounded != "" {
			segments = nil // Google's results are not weighed (forge 67d)
		}
		if err := retrieval.Vote(tx, args.Principal.TenantID, segments, from, to); err != nil {
			return err
		}
		round.Feedback = string(to)
		return tx.Model(&round).Update("feedback", round.Feedback).Error
	})
	return round, from, err
}

// presume gives a finished reply the verdict it has until its person says
// otherwise, 👍 (forge 15o), in its row and in done. A stopped or failed
// round gets none. A failure is logged: the reply is stored already.
func (s *service) presume(args features.ServiceArgs, done *conversation.Round) {
	if done.Status != http.StatusOK || done.Reply == "" || done.Feedback != "" {
		return
	}
	args.Ctx = context.WithoutCancel(args.Context())
	if _, _, err := s.judge(args, done.ID, retrieval.FeedbackCorrect); err != nil {
		log.With("roundId", done.ID).Error(args.Context(), err, "cannot count the reply of round %d as correct", done.ID)
		return
	}
	done.Feedback = string(retrieval.FeedbackCorrect)
}
