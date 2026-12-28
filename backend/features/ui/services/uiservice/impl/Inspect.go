package impl

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/ui"
	"github.com/SgtFlame/foundation/backend/features/ui/services/uiservice"
)

// Inspect begins or ends inspecting an open session (forge 97c-1).
func (s *service) Inspect(args uiservice.InspectArgs) uiservice.InspectResponse {
	if args.On {
		if err := mayInspect(args.ServiceArgs, args.Session.Page()); err != nil {
			return uiservice.InspectResponse{Common: *args.Fail(authz.Status, err)}
		}
	}
	if f := args.Session.Inspect(args.ServiceArgs, args.On); f != nil {
		return uiservice.InspectResponse{Common: *f}
	}
	return uiservice.InspectResponse{Common: features.OK()}
}

// mayInspect is nil when the principal may ask where a page's nodes came
// from: a member who may change its app. A dry page (the Prefab Editor's
// canvas) names its nodes already.
func mayInspect(args features.ServiceArgs, page ui.Page) error {
	if page.App == "" || page.Dry || args.Principal.Guest {
		return log.Code("may_not_inspect").New("this page cannot be changed from here")
	}
	resource := authz.Tenant(args.Principal) + "/app:" + page.App
	return authz.Check(args.Context(), args.Principal, "app.write", resource).Err("app.write", resource)
}
