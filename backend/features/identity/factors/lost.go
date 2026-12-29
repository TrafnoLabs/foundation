package factors

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"gorm.io/gorm"
)

// Getting back in without the second step (forge 88l-6), for somebody whose
// phone and recovery codes are both gone. The password, the mailbox and
// LostWait without an answer stand in for the step together: each day of the
// wait the account's address and every place it is signed in are told, and
// one press there stops it.

const (
	// LostWait is how long the account's person is asked for.
	LostWait = 3 * 24 * time.Hour
	// AddressFor is how long an address must have been the account's to
	// count, so that changing it first gains nothing.
	AddressFor = 30 * 24 * time.Hour

	startLinkFor  = 24 * time.Hour
	returnLinkFor = 7 * 24 * time.Hour
	// mailAgain is how soon a link is mailed again when it is asked for again.
	mailAgain = 10 * time.Minute
)

var (
	// ErrNoWayBack is an account that cannot get back in by mail.
	ErrNoWayBack = errors.New("the account has no address that counts, or the server sends no mail")
	// ErrLostStopped is a wait the account's person stopped: the password
	// is known to somebody else, and must change first.
	ErrLostStopped = errors.New("getting back in was stopped by the account's person")
	// ErrLostEnded is a link that is unknown, too old or used.
	ErrLostEnded = errors.New("the link to get back in has ended")
)

// Letter is a mail about an account, whose link goes only to its address.
type Letter struct {
	To, Subject, Body string
	Path              string // of the link after the server's address; none when empty
}

var mailer atomic.Pointer[func(context.Context, Letter) error]

// InstallMail sets who mails the letters (wired by serve). It fails when the
// server cannot send mail or has no public address.
func InstallMail(mail func(ctx context.Context, l Letter) error) { mailer.Store(&mail) }

func (k Keeper) mail(ctx context.Context, l Letter) error {
	send := k.Mail
	if send == nil {
		p := mailer.Load()
		if p == nil {
			return ErrNoWayBack
		}
		send = *p
	}
	return send(ctx, l)
}

// SendLetter mails a letter, or gives ErrNoWayBack on a server that cannot.
func SendLetter(ctx context.Context, l Letter) error { return Keeper{}.mail(ctx, l) }

func lostOf(tx *gorm.DB, user uint64) (row identity.LostFactor, err error) {
	return row, tx.Where("user_id = ?", user).Limit(1).Find(&row).Error
}

// Lose mails u, whose password was right, the link that begins the wait, or
// after it the one that ends it. It gives when the wait ends while it runs.
func (k Keeper) Lose(ctx context.Context, u identity.User) (until *time.Time, err error) {
	address, since, _, err := k.wayBack(k.DB.WithContext(ctx), u)
	if err != nil {
		return nil, err
	}
	if address == "" || k.now().Before(since.Add(AddressFor)) {
		return nil, ErrNoWayBack
	}
	token, hash, err := identity.NewRefreshToken()
	if err != nil {
		return nil, err
	}
	var letter Letter
	err = k.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := identity.LockUser(tx, &u); err != nil {
			return err
		}
		row, err := lostOf(tx, u.ID)
		if err != nil {
			return err
		}
		if row.ID != 0 && row.Address != address {
			if err := tx.Delete(&row).Error; err != nil {
				return err
			}
			row = identity.LostFactor{}
		}
		now := k.now()
		switch {
		case row.StoppedAt != nil:
			return ErrLostStopped
		case row.OpensAt != nil && now.Before(*row.OpensAt):
			until = row.OpensAt
			return nil
		case row.ID != 0 && now.Before(row.MailedAt.Add(mailAgain)):
			return nil // it is on its way
		}
		row.UserID, row.Address, row.Hash, row.MailedAt, row.TellAt = u.ID, address, hash, now, nil
		letter = startLetter(u, address, token)
		if row.OpensAt != nil {
			letter = returnLetter(u, address, token)
		}
		return tx.Save(&row).Error
	})
	if err != nil || letter.To == "" {
		return until, err
	}
	if err := k.mail(ctx, letter); err != nil {
		lostLog.With("userId", u.ID).Error(ctx, err, "the link to get back in was not mailed")
		// So that the next ask mails one
		if err := k.DB.WithContext(ctx).Model(&identity.LostFactor{}).Where("user_id = ? AND hash = ?", u.ID, hash).Update("mailed_at", time.Time{}).Error; err != nil {
			return nil, err
		}
		return nil, ErrNoWayBack
	}
	return nil, nil
}

// stillWay tells whether the wait's letters go where u's letters go now.
func (k Keeper) stillWay(tx *gorm.DB, u identity.User, row identity.LostFactor) (bool, error) {
	address, since, private, err := k.wayBack(tx, u)
	if err != nil || address == "" || u.Disabled {
		return false, err
	}
	// A wait that began before the private address was old enough goes on
	before := private && row.Address == u.Email && row.CreatedAt.Before(since.Add(AddressFor))
	return address == row.Address || before, nil
}

var lostLog = logging.In("identity").Tags("lost")

// What a link does.
const (
	LinkStarts  = "start"
	LinkWaits   = "waiting"
	LinkReturns = "return"
	LinkStops   = "stop"
)

const stopSealedAs = "lost/stop"

// stopToken is the link by which the mailbox stops the wait. It is sealed
// rather than stored, so that each day's letter has one that works.
func (k Keeper) stopToken(row identity.LostFactor) (string, error) {
	raw, err := json.Marshal([]string{strconv.FormatUint(row.ID, 10), row.OpensAt.UTC().Format(time.RFC3339)})
	if err != nil {
		return "", err
	}
	return k.Cipher.Encrypt("identity", stopSealedAs, string(raw))
}

func (k Keeper) byLink(tx *gorm.DB, token string) (row identity.LostFactor, does string, err error) {
	if token == "" {
		return row, "", ErrLostEnded
	}
	if raw, err := k.Cipher.Decrypt("identity", stopSealedAs, token); err == nil {
		var is []string
		if err := json.Unmarshal([]byte(raw), &is); err != nil || len(is) != 2 {
			return row, "", ErrLostEnded
		}
		if err := tx.Where("id = ? AND stopped_at IS NULL", is[0]).Limit(1).Find(&row).Error; err != nil {
			return row, "", err
		}
		if row.ID == 0 || row.OpensAt == nil || row.OpensAt.UTC().Format(time.RFC3339) != is[1] {
			return row, "", ErrLostEnded
		}
		return row, LinkStops, nil
	}
	if err := tx.Where("hash = ? AND stopped_at IS NULL", identity.HashToken(token)).Limit(1).Find(&row).Error; err != nil {
		return row, "", err
	}
	now := k.now()
	switch {
	case row.ID == 0:
		return row, "", ErrLostEnded
	case row.OpensAt == nil:
		does = LinkStarts
		if now.After(row.MailedAt.Add(startLinkFor)) {
			return row, "", ErrLostEnded
		}
	case now.Before(*row.OpensAt):
		does = LinkWaits
	case row.MailedAt.Before(*row.OpensAt): // the link that began it
		return row, "", ErrLostEnded
	default:
		does = LinkReturns
		if now.After(row.MailedAt.Add(returnLinkFor)) {
			return row, "", ErrLostEnded
		}
	}
	return row, does, nil
}

// LookLost is what a mailed link does, and when the wait ends if it runs.
// Opening a link changes nothing, since mail programs open them too.
func (k Keeper) LookLost(ctx context.Context, token string) (does string, until *time.Time, err error) {
	row, does, err := k.byLink(k.DB.WithContext(ctx), token)
	return does, row.OpensAt, err
}

// StartLost begins the wait.
func (k Keeper) StartLost(ctx context.Context, token string) (until time.Time, err error) {
	var u identity.User
	var row identity.LostFactor
	err = k.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var does string
		if row, does, err = k.byLink(tx, token); err != nil {
			return err
		}
		if does == LinkWaits { // pressed twice
			return nil
		}
		if does != LinkStarts {
			return ErrLostEnded
		}
		if err := tx.First(&u, row.UserID).Error; err != nil {
			return err
		}
		if ok, err := k.stillWay(tx, u, row); err != nil || !ok {
			return cmp.Or(err, ErrLostEnded)
		}
		opens, tell := k.now().Add(LostWait), k.now()
		row.OpensAt, row.TellAt = &opens, &tell
		r := tx.Model(&identity.LostFactor{}).Where("id = ? AND opens_at IS NULL", row.ID).Updates(map[string]any{"opens_at": opens, "tell_at": tell})
		if r.Error == nil && r.RowsAffected != 1 {
			return ErrLostEnded
		}
		return r.Error
	})
	if err != nil {
		return until, err
	}
	if _, err := k.SweepLost(ctx); err != nil { // the sweep tells of it otherwise
		lostLog.Warn(ctx, "a wait to get back in began and was not told of yet: %v", err)
	}
	return *row.OpensAt, nil
}

// StopLost stops the wait: the account's person says it was not them.
// Nobody can ask again until the password has changed.
func (k Keeper) StopLost(ctx context.Context, token string, user uint64) error {
	tx := k.DB.WithContext(ctx)
	id := uint64(0)
	if token != "" {
		row, does, err := k.byLink(tx, token)
		if err != nil {
			return err
		}
		if does != LinkStops {
			return ErrLostEnded
		}
		id = row.ID
	}
	q := tx.Model(&identity.LostFactor{}).Where("stopped_at IS NULL AND opens_at IS NOT NULL")
	if id != 0 {
		q = q.Where("id = ?", id)
	} else {
		q = q.Where("user_id = ?", user)
	}
	r := q.Updates(map[string]any{"stopped_at": k.now(), "tell_at": nil, "hash": ""})
	if r.Error == nil && r.RowsAffected == 0 {
		return ErrLostEnded
	}
	return r.Error
}

// LostOf is when somebody gets into the user's account without its second
// step, unless it is stopped; nil when nobody asked.
func LostOf(tx *gorm.DB, user uint64) (*time.Time, error) {
	row, err := lostOf(tx, user)
	if err != nil || row.StoppedAt != nil {
		return nil, err
	}
	return row.OpensAt, nil
}

// Found ends the wait of somebody who gave their second step after all.
// One that was stopped stays so.
func (k Keeper) Found(ctx context.Context, user uint64) error {
	return k.DB.WithContext(ctx).Where("user_id = ? AND stopped_at IS NULL", user).Delete(&identity.LostFactor{}).Error
}

// LostUser is whose link this is, once it may let them in: for the caller to
// check the password.
func (k Keeper) LostUser(ctx context.Context, token string) (u identity.User, err error) {
	tx := k.DB.WithContext(ctx)
	row, does, err := k.byLink(tx, token)
	if err != nil {
		return u, err
	}
	if does != LinkReturns {
		return u, ErrLostEnded
	}
	if err := tx.First(&u, row.UserID).Error; err != nil {
		return u, err
	}
	if ok, err := k.stillWay(tx, u, row); err != nil || !ok {
		return u, cmp.Or(err, ErrLostEnded)
	}
	return u, nil
}

// ReturnLost takes the link, and with it the methods that were lost: the
// next sign-in sets up a new one. The caller has checked the password.
func (k Keeper) ReturnLost(ctx context.Context, sessions identity.Sessions, u identity.User, token string) error {
	return k.forget(ctx, sessions, u, Notice{Kind: LostDone}, func(tx *gorm.DB) error {
		var row identity.LostFactor
		if err := tx.Where("user_id = ?", u.ID).Limit(1).Find(&row).Error; err != nil {
			return err
		}
		own, err := identity.PrivateAddressOf(tx, u.ID)
		if err != nil {
			return err
		}
		if row.Address != own.Address { // who reads the account's own address may be a business
			if err := identity.ProveAddress(tx, u.ID); err != nil {
				return err
			}
		}
		r := tx.Where("user_id = ? AND hash = ? AND stopped_at IS NULL", u.ID, identity.HashToken(token)).Delete(&identity.LostFactor{})
		if r.Error == nil && r.RowsAffected != 1 {
			return ErrLostEnded
		}
		return r.Error
	})
}

// SweepLost tells people of the waits that are due: each day that somebody
// gets into their account, and at the end the link that lets them in. Every
// process asks for it now and then; each telling is one process's.
func (k Keeper) SweepLost(ctx context.Context) (told int, err error) {
	var due []identity.LostFactor
	if err := k.DB.WithContext(ctx).Where("tell_at <= ? AND stopped_at IS NULL AND opens_at IS NOT NULL", k.now()).Find(&due).Error; err != nil {
		return 0, err
	}
	for _, row := range due {
		if err := k.tellLost(ctx, row); err != nil {
			lostLog.With("userId", row.UserID).Error(ctx, err, "a wait to get back in was not told of; it is tried again")
			continue
		}
		told++
	}
	return told, nil
}

func (k Keeper) tellLost(ctx context.Context, row identity.LostFactor) error {
	tx := k.DB.WithContext(ctx)
	var u identity.User
	if err := tx.First(&u, row.UserID).Error; err != nil {
		return err
	}
	if ok, err := k.stillWay(tx, u, row); err != nil {
		return err
	} else if !ok {
		return tx.Delete(&row).Error
	}
	now := k.now()
	ends := !now.Before(*row.OpensAt)
	token, hash, err := identity.NewRefreshToken()
	if err != nil {
		return err
	}
	// Claimed until it is sent, so a failure is tried again
	set := map[string]any{"tell_at": now.Add(mailAgain)}
	if ends {
		set["hash"], set["mailed_at"] = hash, now
	}
	r := tx.Model(&identity.LostFactor{}).Where("id = ? AND tell_at <= ? AND stopped_at IS NULL", row.ID, now).Updates(set)
	if r.Error != nil || r.RowsAffected != 1 {
		return r.Error
	}
	var next any // no more after the last
	if ends {
		err = k.mail(ctx, returnLetter(u, row.Address, token))
	} else {
		var stop string
		if stop, err = k.stopToken(row); err != nil {
			return err
		}
		n := Notice{Kind: LostWaiting, By: row.OpensAt.UTC().Format("January 2 at 15:04") + " UTC", InApp: true}
		subject, body := n.Text()
		err = k.mail(ctx, Letter{To: row.Address, Subject: subject, Body: body + "\n\nIf it was not you, stop it here:", Path: "/lost#" + stop})
		k.tell(ctx, u, n)
		at := now.Add(24 * time.Hour)
		if at.After(*row.OpensAt) {
			at = *row.OpensAt
		}
		next = at
	}
	if err != nil {
		return err
	}
	return tx.Model(&identity.LostFactor{}).Where("id = ? AND stopped_at IS NULL", row.ID).Update("tell_at", next).Error
}

func startLetter(u identity.User, to, token string) Letter {
	return Letter{To: to, Subject: "Get back in to your account",
		Body: "Somebody gave the right password for your Axiom account (" + u.Username + ") and said that they lost their second step.\n\nIf it was you, open this link within a day. It begins a wait of three days, in which you are told each day; then you are mailed a second link, which lets you in.\n\nIf it was not you, do not open it, and change your password in Account › Security: somebody knows it.",
		Path: "/lost#" + token}
}

func returnLetter(u identity.User, to, token string) Letter {
	return Letter{To: to, Subject: "You can get back in to your account now",
		Body: "The wait is over. Open this link within a week and give your password for " + u.Username + "; then you set up a new second step.\n\nIf it was not you, change your password in Account › Security: somebody knows it.",
		Path: "/lost#" + token}
}
