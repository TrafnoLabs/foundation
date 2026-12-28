package sheets

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
	"github.com/SgtFlame/foundation/backend/features/text/xlsx"
)

// ExcelPath is where a spreadsheet's Excel files are read and written.
const ExcelPath = "/api/v1/sheets/excel"

var log = logging.In("sheets")

// RegisterExcel adds the two routes the browser brings an Excel file in and
// takes one out with (forge 80a-4): the file, or the spreadsheet, is the
// body, and nothing of either is kept. The browser makes the spreadsheet of
// what read gives, since it alone knows what formulas mean.
func RegisterExcel(router gin.IRouter, convert func() xlsx.Converter) {
	g := router.Group(ExcelPath, rest.RequireUser())
	g.POST("read", func(c *gin.Context) {
		excel(c, xlsx.MaxBytes, xlsx.ErrTooLarge.Error(), "application/json", func(args features.ServiceArgs, in []byte) ([]byte, error) {
			return convert().Read(args.Context(), in)
		})
	})
	g.POST("write", func(c *gin.Context) {
		excel(c, xlsx.MaxBook, "this spreadsheet is too large to write as an Excel file", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", func(args features.ServiceArgs, in []byte) ([]byte, error) {
			return convert().Write(args.Context(), in)
		})
	})
}

func excel(c *gin.Context, most int64, tooLarge, contentType string, do func(features.ServiceArgs, []byte) ([]byte, error)) {
	c.Header("Cache-Control", "no-store")
	args := rest.Args(c)
	fail := func(status uint16, err error) {
		c.JSON(int(status), rest.StatusFrom(*args.Fail(status, err)))
	}
	resource := authz.Tenant(args.Principal)
	if err := authz.Check(args.Context(), args.Principal, parseservice.Action, resource).Err(parseservice.Action, resource); err != nil {
		fail(authz.Status, err)
		return
	}
	in, err := io.ReadAll(io.LimitReader(c.Request.Body, most+1))
	switch {
	case err != nil:
		fail(http.StatusBadRequest, log.Code("bad_request").New("the file did not arrive whole"))
		return
	case int64(len(in)) > most:
		fail(http.StatusRequestEntityTooLarge, log.Code("file_too_large").New(tooLarge))
		return
	}
	out, err := do(args, in)
	var wrong *xlsx.ErrFile
	switch {
	case errors.As(err, &wrong):
		fail(http.StatusUnprocessableEntity, log.Code("excel_unreadable").New(wrong.Message))
	case err != nil:
		fail(http.StatusInternalServerError, log.Wrap(err))
	default:
		c.Data(http.StatusOK, contentType, out)
	}
}
