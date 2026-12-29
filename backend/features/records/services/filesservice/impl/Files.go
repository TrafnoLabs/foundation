package impl

import (
	"errors"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"io"
	"net/http"
	"regexp"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/records/services/filesservice"
)

var uploadID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func (s *service) unavailable(args features.ServiceArgs) *features.ServiceResponse {
	if s.store == nil {
		return args.Fail(http.StatusServiceUnavailable, log.Code("files_unavailable").New("files are not kept here"))
	}
	return nil
}

func badUpload(args features.ServiceArgs, upload string) *features.ServiceResponse {
	if !uploadID.MatchString(upload) {
		return args.Fail(http.StatusBadRequest, log.Code("bad_upload").Errorf("%q is not an upload id", upload))
	}
	return nil
}

func (s *service) PutPart(args filesservice.PutPartArgs) filesservice.PutPartResponse {
	if f := s.unavailable(args.ServiceArgs); f != nil {
		return filesservice.PutPartResponse{Common: *f}
	}
	if f := badUpload(args.ServiceArgs, args.Upload); f != nil {
		return filesservice.PutPartResponse{Common: *f}
	}
	if args.Index < 0 || len(args.Data) > files.PartSize {
		return filesservice.PutPartResponse{Common: *args.Fail(http.StatusBadRequest, log.Code("bad_part").Errorf("a part is at most %d bytes, at an index from 0", files.PartSize))}
	}
	if err := s.store.PutPart(args.Context(), args.Principal.TenantID, args.Upload, args.Index, args.Data); err != nil {
		if trial.Refused(err) {
			return filesservice.PutPartResponse{Common: *args.Fail(http.StatusConflict, err)}
		}
		return filesservice.PutPartResponse{Common: *args.Fail(http.StatusInternalServerError, err)}
	}
	return filesservice.PutPartResponse{Common: features.OK()}
}

func (s *service) GetPart(args filesservice.GetPartArgs) filesservice.GetPartResponse {
	if f := s.unavailable(args.ServiceArgs); f != nil {
		return filesservice.GetPartResponse{Common: *f}
	}
	if f := badUpload(args.ServiceArgs, args.Upload); f != nil {
		return filesservice.GetPartResponse{Common: *f}
	}
	raw, err := s.store.GetPart(args.Context(), args.Principal.TenantID, args.Upload, args.Index)
	if errors.Is(err, files.ErrNoPart) {
		return filesservice.GetPartResponse{Common: *args.Fail(http.StatusNotFound, log.Code("no_part").Wrap(err))}
	}
	if err != nil {
		return filesservice.GetPartResponse{Common: *args.Fail(http.StatusInternalServerError, err)}
	}
	return filesservice.GetPartResponse{Common: features.OK(), Data: raw}
}

func (s *service) DropParts(args filesservice.DropPartsArgs) filesservice.DropPartsResponse {
	if f := s.unavailable(args.ServiceArgs); f != nil {
		return filesservice.DropPartsResponse{Common: *f}
	}
	if f := badUpload(args.ServiceArgs, args.Upload); f != nil {
		return filesservice.DropPartsResponse{Common: *f}
	}
	if err := s.store.DropParts(args.Context(), args.Principal.TenantID, args.Upload, args.Parts); err != nil {
		return filesservice.DropPartsResponse{Common: *args.Fail(http.StatusInternalServerError, err)}
	}
	return filesservice.DropPartsResponse{Common: features.OK()}
}

func (s *service) Put(args filesservice.PutArgs) filesservice.PutResponse {
	if f := s.unavailable(args.ServiceArgs); f != nil {
		return filesservice.PutResponse{Common: *f}
	}
	if f := badUpload(args.ServiceArgs, args.Upload); f != nil {
		return filesservice.PutResponse{Common: *f}
	}
	ref, err := s.store.PutParts(args.Context(), args.Principal.TenantID, args.Principal.UserID, args.Upload, args.Parts, args.Name, args.ContentType, args.Max)
	if errors.Is(err, data.ErrTooLarge) {
		return filesservice.PutResponse{Common: *args.Fail(http.StatusRequestEntityTooLarge, log.Code("file_too_large").New("the file is too large"))}
	}
	if trial.Refused(err) {
		return filesservice.PutResponse{Common: *args.Fail(http.StatusConflict, err)}
	}
	if err != nil {
		return filesservice.PutResponse{Common: *args.Fail(http.StatusInternalServerError, err)}
	}
	return filesservice.PutResponse{Common: features.OK(), File: ref}
}

func (s *service) Uploader(args filesservice.UploaderArgs) filesservice.UploaderResponse {
	if f := s.unavailable(args.ServiceArgs); f != nil {
		return filesservice.UploaderResponse{Common: *f}
	}
	user, ok, err := s.store.Uploader(args.Context(), args.Principal.TenantID, args.ID)
	if err != nil {
		return filesservice.UploaderResponse{Common: *args.Fail(http.StatusInternalServerError, err)}
	}
	return filesservice.UploaderResponse{Common: features.OK(), User: user, Found: ok}
}

func (s *service) Delete(args filesservice.DeleteArgs) filesservice.DeleteResponse {
	if f := s.unavailable(args.ServiceArgs); f != nil {
		return filesservice.DeleteResponse{Common: *f}
	}
	if err := s.store.Delete(args.Context(), args.Principal.TenantID, args.ID); err != nil {
		return filesservice.DeleteResponse{Common: *args.Fail(http.StatusInternalServerError, err)}
	}
	return filesservice.DeleteResponse{Common: features.OK()}
}

func (s *service) CopyTo(args filesservice.CopyToArgs) filesservice.CopyToResponse {
	if f := s.unavailable(args.ServiceArgs); f != nil {
		return filesservice.CopyToResponse{Common: *f}
	}
	if args.Principal.Kind != features.PrincipalService || args.To == 0 {
		return filesservice.CopyToResponse{Common: *args.Fail(http.StatusForbidden, log.Code("not_the_server").New("only the server copies files between tenants"))}
	}
	ok, err := s.store.CopyTo(args.Context(), args.Principal.TenantID, args.To, args.ID)
	if err != nil {
		return filesservice.CopyToResponse{Common: *args.Fail(http.StatusInternalServerError, err)}
	}
	return filesservice.CopyToResponse{Common: features.OK(), Found: ok}
}

// Get sends the file's reference, then its content in parts of at most
// files.PartSize, until the read ends.
func (s *service) Get(args filesservice.GetArgs) *filesservice.GetRequest {
	parts := make(chan filesservice.GetPart, 4)
	ctx := args.Context()
	send := func(p filesservice.GetPart) bool {
		select {
		case parts <- p:
			return true
		case <-ctx.Done():
			return false
		}
	}
	go func() {
		defer close(parts)
		if f := s.unavailable(args.ServiceArgs); f != nil {
			send(filesservice.GetPart{Failed: f})
			return
		}
		r, ref, ok, err := s.store.Open(ctx, args.Principal.TenantID, args.ID)
		if err != nil {
			send(filesservice.GetPart{Failed: args.Fail(http.StatusInternalServerError, err)})
			return
		}
		if !ok {
			send(filesservice.GetPart{Missing: true})
			return
		}
		defer r.Close()
		if !send(filesservice.GetPart{File: &ref}) {
			return
		}
		buf := make([]byte, files.PartSize)
		for {
			n, err := io.ReadFull(r, buf)
			if n > 0 && !send(filesservice.GetPart{Data: append([]byte(nil), buf[:n]...)}) {
				return
			}
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return
			}
			if err != nil {
				send(filesservice.GetPart{Failed: args.Fail(http.StatusInternalServerError, log.Wrap(err))})
				return
			}
		}
	}()
	return &filesservice.GetRequest{Parts: parts}
}
