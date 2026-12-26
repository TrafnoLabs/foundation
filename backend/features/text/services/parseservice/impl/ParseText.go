package impl

import (
	"encoding/json"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/text/delimited"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

type fileRef = records.FileRef

func itoa(n uint64) string { return strconv.FormatUint(n, 10) }

func (s *service) ParseText(args parseservice.ParseTextArgs) parseservice.ParseTextResponse {
	resource := authz.Tenant(args.Principal)
	if err := authz.Check(args.Context(), args.Principal, parseservice.Action, resource).Err(parseservice.Action, resource); err != nil {
		return parseservice.ParseTextResponse{Common: *args.Fail(authz.Status, err)}
	}
	content, name := args.Text, ""
	if args.File != "" {
		b, n, fail := s.read(args.ServiceArgs, args.File)
		if fail != nil {
			return parseservice.ParseTextResponse{Common: *fail}
		}
		name = n
		var err error
		if content, err = delimited.Decode(b); err != nil {
			return parseservice.ParseTextResponse{Common: *args.Fail(http.StatusBadRequest, log.Code("text_unreadable").New(err.Error()))}
		}
	}
	var doc prosemirror.Node
	if ext := strings.ToLower(path.Ext(name)); args.Markdown || ext == ".md" || ext == ".markdown" {
		doc = prosemirror.FromMarkdown(content)
	} else {
		doc = prosemirror.FromPlainText(content)
	}
	raw, err := json.Marshal(prosemirror.File{Format: prosemirror.Format, Doc: doc})
	if err != nil {
		return parseservice.ParseTextResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	return parseservice.ParseTextResponse{Common: features.OK(), File: raw, Name: name}
}
