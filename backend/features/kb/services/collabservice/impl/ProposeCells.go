package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/text/sheet"
)

// ProposeCells has the room's writer put the proposals in while the
// workbook is open, since only a browser reads what is typed in a cell; in
// the file they wait for the next one that opens it.
func (s *service) ProposeCells(args collabservice.ProposeCellsArgs) collabservice.ProposeCellsResponse {
	if len(args.Cells) == 0 {
		return collabservice.ProposeCellsResponse{Common: *args.Fail(http.StatusBadRequest, log.Code("no_edits").New("no cells are proposed"))}
	}
	common, live := s.changeFile(args.ServiceArgs, args.Path, "sheet",
		func(r *room, id string) (<-chan control, bool) {
			return r.sendCells(id, proposedCells{Version: args.Version, Sheets: args.Cells})
		},
		func(content []byte) ([]byte, error) { return sheet.Propose(content, args.Version, args.Cells) })
	return collabservice.ProposeCellsResponse{Common: common, Live: live}
}
