package guest

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/leaving"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Guests delete their account themselves (forge 88k-9a,
// documentation/MultiTenant.md › Deleting an account), with a code mailed to
// them, since most have no password. For seven days a sign-in code brings it
// back.

// leavePurpose keeps the code that deletes an account from being one that
// signs in, and the other way round.
const leavePurpose = "leave"

func (d Deps) keeper() leaving.Keeper { return leaving.Keeper{DB: d.DB, Now: d.Now} }

// me is the guest who asks, or answers why there is none.
func (s *Server) me(c *gin.Context, d Deps) (u identity.User, ok bool) {
	p, err := Authenticate(c.Request, d.Signer)
	if err == nil {
		err = d.DB.WithContext(c.Request.Context()).First(&u, p.UserID).Error
	}
	if err == nil && !u.Disabled {
		return u, true
	}
	code := "unauthenticated"
	if errors.Is(err, identity.ErrExpired) {
		code = "session_expired"
	}
	fail(c, http.StatusUnauthorized, code, "sign in first")
	return u, false
}

// onlyGuest refuses a person who belongs to a tenant too: what they own is
// settled in the workbench, where they see it.
func onlyGuest(c *gin.Context, gdb *gorm.DB, u identity.User) bool {
	var n int64
	err := gdb.WithContext(c.Request.Context()).Model(&identity.Membership{}).Where("user_id = ? AND kind <> ?", u.ID, identity.KindGuest).Count(&n).Error
	switch {
	case err != nil:
		fail(c, http.StatusServiceUnavailable, "unavailable", "try again in a minute")
	case n > 0:
		fail(c, http.StatusConflict, "member", "you use Axiom itself with this account too: delete it there, in Account")
	default:
		return true
	}
	return false
}

// leaveCode mails the code that deleting the account asks for.
func (s *Server) leaveCode(c *gin.Context) {
	if !onHost(c) {
		return
	}
	d := s.Deps()
	u, ok := s.me(c, d)
	if !ok || !onlyGuest(c, d.DB, u) {
		return
	}
	d.Purpose = leavePurpose
	f := IssueCode(c.Request.Context(), d, ClientIP(c), u.Email, func(n string) *Message {
		return &Message{To: u.Email, Subject: n + " is the code to delete your account",
			Body: "Your code to delete your account is " + n + ".\n\nIt works for ten minutes. If you did not ask for it, somebody else may be signed in as you: do not give it to anybody, and sign out of your guest account everywhere."}
	})
	if f != nil {
		f.answer(c)
		return
	}
	c.JSON(http.StatusOK, gin.H{"sent": true, "email": u.Email})
}

// leave deletes the guest's account, given that code.
func (s *Server) leave(c *gin.Context) {
	if !onHost(c) {
		return
	}
	d := s.Deps()
	u, ok := s.me(c, d)
	if !ok || !onlyGuest(c, d.DB, u) {
		return
	}
	var req struct{ Code string }
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "bad_code", "give the code from the email")
		return
	}
	d.Purpose = leavePurpose
	if f := CheckCode(c.Request.Context(), d, u.Email, req.Code); f != nil {
		f.answer(c)
		return
	}
	until, f := d.keeper().Close(rest.Args(c), u, nil, u.ID)
	if f != nil {
		fail(c, int(f.Code), f.ErrorCode, f.Message)
		return
	}
	clearSession(c)
	c.JSON(http.StatusOK, gin.H{"until": until.UTC().Format(time.RFC3339)})
}

// closedGuest is the guest with this email whose account was deleted and can
// still come back, and until when.
func closedGuest(ctx context.Context, gdb *gorm.DB, email string) (identity.User, *time.Time) {
	email = strings.ToLower(strings.TrimSpace(email))
	var users []identity.User
	if email == "" || gdb.WithContext(ctx).Where("LOWER(email) = ? AND disabled = ?", email, true).Order("id").Find(&users).Error != nil {
		return identity.User{}, nil
	}
	for _, u := range users {
		var guest int64
		if gdb.WithContext(ctx).Model(&identity.Membership{}).Where("user_id = ? AND kind = ?", u.ID, identity.KindGuest).Count(&guest).Error != nil || guest == 0 {
			continue
		}
		if until, err := leaving.Closed(gdb.WithContext(ctx), u.ID); err == nil && until != nil {
			return u, until
		}
	}
	return identity.User{}, nil
}

// backMessage mails a sign-in code to somebody who deleted their account: it
// says that using it brings the account back.
func backMessage(u identity.User, until time.Time, code string) *Message {
	return &Message{To: u.Email, Subject: code + " brings your account back",
		Body: "You deleted your guest account, and what is yours is removed for good on " + until.UTC().Format("January 2, 2006") + ".\n\nTo have it back, and be signed in, enter the code " + code +
			". It works for ten minutes. If you want your account gone, do nothing."}
}
