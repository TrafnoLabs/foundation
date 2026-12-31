package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
)

// Agreement is the server's license agreement, for whoever is signed in.
func (s *service) Agreement(args identityservice.AgreementArgs) identityservice.AgreementResponse {
	u, f := s.mine(args.ServiceArgs)
	if f != nil {
		return identityservice.AgreementResponse{Common: *f}
	}
	return s.agreement(args.ServiceArgs, u)
}

func (s *service) agreement(args features.ServiceArgs, u identity.User) identityservice.AgreementResponse {
	a, ok := identity.CurrentAgreement()
	if !ok {
		return identityservice.AgreementResponse{Common: features.OK()}
	}
	at, err := identity.AgreementAccepted(args.Context(), s.db, u.ID, a.Version)
	if err != nil {
		return identityservice.AgreementResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	return identityservice.AgreementResponse{Common: features.OK(), Agreement: a, AcceptedAt: at}
}

// AcceptAgreement keeps the person's yes to exactly the words they saw.
func (s *service) AcceptAgreement(args identityservice.AcceptAgreementArgs) identityservice.AgreementResponse {
	u, f := s.mine(args.ServiceArgs)
	if f != nil {
		return identityservice.AgreementResponse{Common: *f}
	}
	a, ok := identity.CurrentAgreement()
	if !ok || a.Version != args.Version || a.Hash() != args.Hash {
		return identityservice.AgreementResponse{Common: *args.Fail(http.StatusConflict, log.Code("agreement_changed").Public("The agreement changed just now. Read it again").New("a yes to other words than the server's"))}
	}
	if err := identity.AcceptAgreement(args.Context(), s.db, u.ID, a, s.clock()); err != nil {
		return identityservice.AgreementResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	log.With("userId", u.ID, "version", a.Version).Info(args.Context(), "the license agreement was accepted")
	return s.agreement(args.ServiceArgs, u)
}
