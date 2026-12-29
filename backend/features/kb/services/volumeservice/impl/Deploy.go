package impl

import (
	"errors"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// Deploy makes a managed Volume hold exactly args.Files (forge 170j-6).
func (s *service) Deploy(args volumeservice.DeployArgs) volumeservice.DeployResponse {
	sa := args.ServiceArgs
	fail := func(f *features.ServiceResponse) volumeservice.DeployResponse {
		return volumeservice.DeployResponse{Common: *f}
	}
	if err := authz.Check(sa.Context(), sa.Principal, "volume.deploy", authz.OnApp).Err("volume.deploy", authz.OnApp); err != nil {
		return fail(sa.Fail(authz.Status, err))
	}
	if args.Class != "" && !args.Class.Valid() {
		return fail(sa.Fail(http.StatusBadRequest, log.Code("unknown_class").With("class", args.Class).
			Errorf("%q is not a data class: use public, internal, confidential or mnpi", args.Class)))
	}
	if err := volumeservice.CheckDeploy(volumeservice.Deploy{Name: args.Name, Files: args.Files, Apps: args.Apps, Guides: args.Guides, Add: args.Add}); err != nil {
		return fail(sa.Fail(http.StatusBadRequest, log.Code("bad_deploy").Errorf("%s", err.Error())))
	}
	tenant := sa.Principal.TenantID
	if args.Global {
		tenant = features.GlobalTenantID
	}
	if tenant == 0 {
		tenant = features.LocalTenantID
	}
	root := kbservice.TenantRoot(s.root, tenant)
	out, err := volumeservice.DeployManaged(root, s.events, volumeservice.Deploy{
		Name: args.Name, Title: args.Title, Global: args.Global, Files: args.Files, Apps: args.Apps, Guides: args.Guides, DryRun: args.DryRun, Add: args.Add,
	})
	if errors.Is(err, volumeservice.ErrPicturesMissing) {
		return fail(sa.Fail(http.StatusConflict, log.Code("pictures_missing").Wrap(err)))
	}
	if err != nil {
		return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	if !args.DryRun {
		class := args.Class
		if class == dataclass.Default {
			class = ""
		}
		if err := volumeservice.SetManagedClass(root, args.Name, class); err != nil {
			return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
		}
		log.With("volumeId", out.VolumeID, "version", out.Version, "written", len(out.Written), "removed", len(out.Removed)).
			Info(sa.Context(), "deployed the managed Library %q", args.Name)
	}
	return volumeservice.DeployResponse{Common: features.OK(), VolumeID: out.VolumeID, Version: out.Version,
		Written: out.Written, Removed: out.Removed, Unchanged: out.Unchanged}
}
