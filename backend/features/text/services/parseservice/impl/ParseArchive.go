package impl

import (
	"errors"
	"mime"
	"net/http"
	"path"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/records/services/filesservice"
	"github.com/SgtFlame/foundation/backend/features/text/archive"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

func (s *service) ParseArchive(args parseservice.ParseArchiveArgs) parseservice.ParseArchiveResponse {
	resource := authz.Tenant(args.Principal)
	if err := authz.Check(args.Context(), args.Principal, parseservice.Action, resource).Err(parseservice.Action, resource); err != nil {
		return parseservice.ParseArchiveResponse{Common: *args.Fail(authz.Status, err)}
	}
	content, name, fail := s.read(args.ServiceArgs, args.File)
	if fail != nil {
		return parseservice.ParseArchiveResponse{Common: *fail}
	}
	read := s.zip()
	if read == nil {
		return parseservice.ParseArchiveResponse{Common: *args.Fail(http.StatusServiceUnavailable, log.Code("zip_unavailable").New("zips cannot be read here"))}
	}
	out := parseservice.ParseArchiveResponse{Common: features.OK(), Files: []parseservice.ArchiveFile{}, Name: name}
	var stored *features.ServiceResponse // why a file could not be kept
	err := read(args.Context(), content, args.Extensions, func(e archive.Entry, body []byte) error {
		f := parseservice.ArchiveFile{Path: e.Path, Why: e.Why, Modified: e.Modified}
		if e.Why == "" {
			ref, fail := s.keep(args.ServiceArgs, path.Base(e.Path), body)
			if fail != nil {
				stored = fail
				return errors.New(fail.Message)
			}
			f.File = &ref
		}
		out.Files = append(out.Files, f)
		return nil
	})
	switch {
	case stored != nil:
		return parseservice.ParseArchiveResponse{Common: *stored}
	case errors.Is(err, archive.ErrTooLarge):
		return parseservice.ParseArchiveResponse{Common: *args.Fail(http.StatusRequestEntityTooLarge, log.Code("file_too_large").New(err.Error()))}
	case err != nil:
		return parseservice.ParseArchiveResponse{Common: *args.Fail(http.StatusBadRequest, log.Code("zip_unreadable").New(err.Error()))}
	}
	return out
}

// keep stores content as a file the principal uploaded.
func (s *service) keep(args features.ServiceArgs, name string, content []byte) (ref fileRef, fail *features.ServiceResponse) {
	store := s.files()
	upload := features.NewTSID()
	id, parts := itoa(upload), 0
	for at := 0; at < len(content) || parts == 0; at += files.PartSize {
		res := store.PutPart(filesservice.PutPartArgs{ServiceArgs: args, Upload: id, Index: parts, Data: content[at:min(at+files.PartSize, len(content))]})
		if res.Common.Code >= 300 {
			return ref, &res.Common
		}
		parts++
	}
	kind := mime.TypeByExtension(path.Ext(name))
	if kind == "" {
		kind = "application/octet-stream"
	}
	res := store.Put(filesservice.PutArgs{ServiceArgs: args, Upload: id, Parts: parts, Name: name, ContentType: kind, Max: archive.MaxFile})
	if res.Common.Code >= 300 {
		return ref, &res.Common
	}
	return res.File, nil
}
