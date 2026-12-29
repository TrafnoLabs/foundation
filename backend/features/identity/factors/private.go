package factors

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"gorm.io/gorm"
)

// The private address of a person (forge 79a-3; identity.PrivateAddress):
// confirmed with a code mailed to it, asked for one again after somebody else
// changed how the account signs in, and the way to a new password.

const (
	// AddressCodeFor is how long a mailed code works, and addressTries how
	// many wrong ones end it.
	AddressCodeFor = 15 * time.Minute
	addressTries   = 5
	// codesPerHour is how many codes one person may have mailed.
	codesPerHour = 5
	// PasswordLinkFor is how long the link to a new password works.
	PasswordLinkFor = time.Hour

	codeSealedAs = "private/code"
)

var (
	// ErrSameAddress is the account's own address, given without saying that
	// nobody else reads it.
	ErrSameAddress = errors.New("the address is the account's own")
	ErrNoAddress   = errors.New("give an email address")
	ErrManyCodes   = errors.New("too many codes were mailed")
	ErrNoCode      = errors.New("no code waits, or it is too old")
	// ErrNoMail is a server that could not send the letter.
	ErrNoMail = errors.New("the server could not send the mail")
)

var privateLog = logging.In("identity").Tags("private")

func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	return fmt.Sprintf("%06d", n), err
}

// GiveAddress mails a code to address, which becomes u's private one when it
// is confirmed. mine says that nobody but u reads the account's own address.
func (k Keeper) GiveAddress(ctx context.Context, u identity.User, address string, mine bool) error {
	address, err := identity.Email(address)
	if err != nil {
		return err
	}
	if address == "" {
		return ErrNoAddress
	}
	if !mine && strings.EqualFold(address, u.Email) {
		return ErrSameAddress
	}
	return k.mailCode(ctx, u, address)
}

// AskAddress mails a code to the private address u has, which signing in
// asks for.
func (k Keeper) AskAddress(ctx context.Context, u identity.User) (masked string, err error) {
	row, err := identity.PrivateAddressOf(k.DB.WithContext(ctx), u.ID)
	if err != nil {
		return "", err
	}
	if row.Address == "" {
		return "", ErrNoCode
	}
	return identity.MaskAddress(row.Address), k.mailCode(ctx, u, row.Address)
}

func (k Keeper) mailCode(ctx context.Context, u identity.User, address string) error {
	code, err := newCode()
	if err != nil {
		return err
	}
	sealed, err := k.Cipher.Encrypt("identity", codeSealedAs, code)
	if err != nil {
		return err
	}
	err = k.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := identity.LockUser(tx, &u); err != nil {
			return err
		}
		row, err := identity.PrivateAddressOf(tx, u.ID)
		if err != nil {
			return err
		}
		now := k.now().UTC()
		if row.MailedFrom == nil || now.After(row.MailedFrom.Add(time.Hour)) {
			row.MailedFrom, row.Mailed = &now, 0
		}
		if row.Mailed >= codesPerHour {
			return ErrManyCodes
		}
		until := now.Add(AddressCodeFor)
		row.UserID, row.Pending, row.Code, row.CodeUntil, row.Wrong = u.ID, address, sealed, &until, 0
		row.Mailed++
		return tx.Save(&row).Error
	})
	if err != nil {
		return err
	}
	err = k.Send(ctx, Letter{To: address, Subject: code + " is your code for Axiom",
		Body: "Your code is " + code + ".\n\nIt confirms this address for the Axiom account " + u.Username + ", and works for 15 minutes. Give it to nobody.\n\nIf you did not ask for it, you can ignore this email."})
	if err != nil {
		privateLog.With("userId", u.ID).Error(ctx, err, "a code was not mailed to a private address")
		return ErrNoMail
	}
	return nil
}

// ConfirmAddress takes the code. The address it was mailed to is then u's
// private one, and the one before it is told.
func (k Keeper) ConfirmAddress(ctx context.Context, u identity.User, given string) error {
	var old, now string
	err := k.takeCode(ctx, u, given, func(tx *gorm.DB, row identity.PrivateAddress) error {
		if row.Address == row.Pending {
			return nil
		}
		old, now = row.Address, row.Pending
		return SetAddress(tx, u.ID, row.Pending, k.now())
	})
	if err == nil && old != "" {
		k.mailLater(ctx, old, "Your private address for Axiom was changed",
			"The Axiom account "+u.Username+" had this private address, and now has another: "+identity.MaskAddress(now)+". Nothing more is sent here.\n\nIf it was not you, sign in, change your password in Account › Security and put this address back in Account › Tenants.")
	}
	return err
}

// ProveAddress takes the code signing in asked for.
func (k Keeper) ProveAddress(ctx context.Context, u identity.User, given string) error {
	return k.takeCode(ctx, u, given, func(tx *gorm.DB, row identity.PrivateAddress) error {
		if row.Address == "" || row.Address != row.Pending { // a code for another says nothing of this one
			return ErrNoCode
		}
		return tx.Model(&identity.User{}).Where("id = ?", u.ID).UpdateColumn("prove_address", false).Error
	})
}

// SetAddress keeps address as user's private one, which they have shown that
// they read.
func SetAddress(tx *gorm.DB, user uint64, address string, now time.Time) error {
	row, err := identity.PrivateAddressOf(tx, user)
	if err != nil {
		return err
	}
	at := now.UTC()
	row.UserID, row.Address, row.Since = user, address, &at
	row.Pending, row.Code, row.CodeUntil, row.ResetHash, row.ResetUntil = "", "", nil, "", nil
	return tx.Save(&row).Error
}

// takeCode uses u's code up and does then with it. A wrong one is counted
// though it fails, so the count is kept outside what is rolled back.
func (k Keeper) takeCode(ctx context.Context, u identity.User, given string, then func(tx *gorm.DB, row identity.PrivateAddress) error) error {
	wrong := false
	err := k.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := identity.LockUser(tx, &u); err != nil {
			return err
		}
		row, err := identity.PrivateAddressOf(tx, u.ID)
		if err != nil {
			return err
		}
		if row.Code == "" || row.CodeUntil == nil || k.now().After(*row.CodeUntil) || row.Wrong >= addressTries {
			return ErrNoCode
		}
		code, err := k.Cipher.Decrypt("identity", codeSealedAs, row.Code)
		if err != nil { // the server's key is another since
			return ErrNoCode
		}
		if subtle.ConstantTimeCompare([]byte(code), []byte(strings.ReplaceAll(strings.TrimSpace(given), " ", ""))) != 1 {
			wrong = true
			return tx.Model(&identity.PrivateAddress{}).Where("id = ?", row.ID).Update("wrong", gorm.Expr("wrong + 1")).Error
		}
		if err := tx.Model(&identity.PrivateAddress{}).Where("id = ?", row.ID).Updates(map[string]any{"code": "", "code_until": nil}).Error; err != nil {
			return err
		}
		return then(tx, row)
	})
	if err == nil && wrong {
		return ErrWrong
	}
	return err
}

// wayBack is where a letter that gets u back in goes: their private address
// once it has been theirs for AddressFor, else the account's own. since is
// from when it is theirs.
func (k Keeper) wayBack(tx *gorm.DB, u identity.User) (address string, since time.Time, private bool, err error) {
	row, err := identity.PrivateAddressOf(tx, u.ID)
	if err != nil {
		return "", since, false, err
	}
	if row.Address != "" && row.Since != nil && (u.Email == "" || !k.now().Before(row.Since.Add(AddressFor))) {
		return row.Address, *row.Since, true, nil
	}
	since = u.CreatedAt
	if u.EmailSince != nil {
		since = *u.EmailSince
	}
	return u.Email, since, false, nil
}

// ForgotPassword mails the link to a new password to the private address of
// whoever has username. The caller answers before it is done, since how long
// it takes tells whether there is such an account.
func (k Keeper) ForgotPassword(ctx context.Context, username string) error {
	tx := k.DB.WithContext(ctx)
	var u identity.User
	if err := tx.Where("username = ? AND disabled = ?", strings.ToLower(strings.TrimSpace(username)), false).Limit(1).Find(&u).Error; err != nil {
		return err
	}
	if u.ID == 0 || !identity.HasPassword(u) {
		return nil
	}
	token, hash, err := identity.NewRefreshToken()
	if err != nil {
		return err
	}
	row, err := identity.PrivateAddressOf(tx, u.ID)
	if err != nil || row.Address == "" {
		return err
	}
	// One each mailAgain, whoever asks
	now := k.now().UTC()
	until := now.Add(PasswordLinkFor)
	r := tx.Model(&identity.PrivateAddress{}).Where("id = ? AND (reset_until IS NULL OR reset_until < ?)", row.ID, until.Add(-mailAgain)).
		Updates(map[string]any{"reset_hash": hash, "reset_until": until})
	if r.Error != nil || r.RowsAffected == 0 {
		return r.Error
	}
	return k.Send(ctx, Letter{To: row.Address, Subject: "Choose a new password for Axiom",
		Body: "Somebody asked for a new password for the Axiom account " + u.Username + ". If it was you, open this link within an hour and choose one.\n\nIf it was not you, do nothing: your password stays as it is.",
		Path: "/lost#" + PasswordLink + token})
}

const (
	// PasswordLink begins a token of ForgotPassword's in a link.
	PasswordLink = "password."
	// LinkSetsPassword is what such a link does, beside LinkStarts and so on.
	LinkSetsPassword = "setsPassword"
)

// passwordUser is whose link token is, while it works.
func (k Keeper) passwordUser(tx *gorm.DB, token string) (u identity.User, err error) {
	token, ok := strings.CutPrefix(token, PasswordLink)
	if !ok || token == "" {
		return u, ErrLostEnded
	}
	var row identity.PrivateAddress
	if err := tx.Where("reset_hash = ? AND reset_until > ?", identity.HashToken(token), k.now().UTC()).Limit(1).Find(&row).Error; err != nil {
		return u, err
	}
	if row.ID == 0 {
		return u, ErrLostEnded
	}
	if err := tx.Where("id = ?", row.UserID).Limit(1).Find(&u).Error; err != nil {
		return u, err
	}
	if u.ID == 0 || u.Disabled {
		return u, ErrLostEnded
	}
	return u, nil
}

// LookPassword is whose password the link would change.
func (k Keeper) LookPassword(ctx context.Context, token string) (username string, err error) {
	u, err := k.passwordUser(k.DB.WithContext(ctx), token)
	return u.Username, err
}

// NewPassword sets the password the link is for, once. A second step is
// still asked, and every session ends.
func (k Keeper) NewPassword(ctx context.Context, token, password string) (u identity.User, err error) {
	if err := identity.CheckPassword(password); err != nil {
		return u, err
	}
	hash, err := identity.HashPassword(password)
	if err != nil {
		return u, err
	}
	err = k.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if u, err = k.passwordUser(tx, token); err != nil {
			return err
		}
		if err := identity.LockUser(tx, &u); err != nil {
			return err
		}
		r := tx.Model(&identity.PrivateAddress{}).Where("user_id = ? AND reset_hash = ?", u.ID, identity.HashToken(strings.TrimPrefix(token, PasswordLink))).
			Updates(map[string]any{"reset_hash": "", "reset_until": nil})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrLostEnded
		}
		// The letter was read, so the address needs no further proof
		if err := tx.Model(&identity.User{}).Where("id = ?", u.ID).Updates(map[string]any{"password_hash": hash, "prove_address": false}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", u.ID).Delete(&identity.LostFactor{}).Error; err != nil {
			return err
		}
		return (identity.Sessions{DB: tx, Now: k.Now}).SignOutEverywhere(tx, u.ID)
	})
	if err == nil {
		k.tell(ctx, u, Notice{Kind: PasswordSet})
	}
	return u, err
}

// KnowDevice tells whether the browser with token was seen with u before,
// and gives the token it should keep. Of a new one, but for u's first, their
// private address is told.
func (k Keeper) KnowDevice(ctx context.Context, u identity.User, token, browser string) (keep string, err error) {
	tx := k.DB.WithContext(ctx)
	now := k.now().UTC()
	if token != "" {
		r := tx.Model(&identity.KnownDevice{}).Where("user_id = ? AND hash = ?", u.ID, deviceHash(u.ID, token)).Update("seen_at", now)
		if r.Error != nil || r.RowsAffected > 0 {
			return token, r.Error
		}
	} else if token, _, err = identity.NewRefreshToken(); err != nil {
		return "", err
	}
	var before int64
	if err := tx.Model(&identity.KnownDevice{}).Where("user_id = ?", u.ID).Count(&before).Error; err != nil {
		return "", err
	}
	if err := tx.Create(&identity.KnownDevice{UserID: u.ID, Hash: deviceHash(u.ID, token), SeenAt: now}).Error; err != nil {
		return "", err
	}
	if before > 0 {
		k.TellPrivately(ctx, []uint64{u.ID}, "Your personal tenant was opened in a new browser",
			"Somebody signed in to your Axiom account "+u.Username+" and opened your personal tenant "+browser+" on "+now.Format("January 2 at 15:04")+" UTC. You are told because it was the first time there.\n\nIf it was not you, change your password in Account › Security, which signs everybody out.")
	}
	return token, nil
}

// deviceHash differs for each person who uses one browser.
func deviceHash(user uint64, token string) string {
	return identity.HashToken(fmt.Sprintf("%d:%s", user, token))
}

// Send mails a letter to an address that only its person may know: an error
// never names it.
func (k Keeper) Send(ctx context.Context, l Letter) error {
	if err := k.mail(ctx, l); err != nil {
		return errors.New(strings.ReplaceAll(err.Error(), l.To, "the address"))
	}
	return nil
}

// TellSide tells the people in a personal side, but not except, in private.
func (k Keeper) TellSide(ctx context.Context, tenant, except uint64, subject, body string) {
	var people []uint64
	err := k.DB.WithContext(ctx).Model(&identity.Membership{}).Joins("JOIN tenants ON tenants.id = memberships.tenant_id").
		Where("tenants.id = ? AND tenants.kind = ? AND memberships.kind = ? AND memberships.user_id <> ?", tenant, identity.TenantPersonal, identity.KindMember, except).Pluck("memberships.user_id", &people).Error
	if err != nil {
		privateLog.With("tenantId", tenant).Error(ctx, err, "the people of a personal tenant were not told: %s", subject)
		return
	}
	k.TellPrivately(ctx, people, subject, body)
}

func (k Keeper) nameOf(ctx context.Context, user uint64) string {
	if name := identity.UserName(ctx, k.DB, user); name != "" {
		return name
	}
	return "Somebody"
}

// TellJoined tells the others in a personal side who came in.
func (k Keeper) TellJoined(ctx context.Context, tenant, user uint64) {
	k.TellSide(ctx, tenant, user, "Somebody came into your personal tenant",
		k.nameOf(ctx, user)+" said yes and is now in the personal tenant "+identity.TenantName(ctx, k.DB, tenant)+". They can see what is in it as you can.\n\nWho is in it is in Account › Tenants.")
}

// TellLeft tells those who are still there who left.
func (k Keeper) TellLeft(ctx context.Context, tenant, user uint64) {
	k.TellSide(ctx, tenant, user, "Somebody left your personal tenant",
		k.nameOf(ctx, user)+" left the personal tenant "+identity.TenantName(ctx, k.DB, tenant)+". What they made there stays.")
}

// TellRemoved tells somebody who was taken out of a personal side, and those
// who are still there.
func (k Keeper) TellRemoved(ctx context.Context, tenant, user uint64) {
	name := identity.TenantName(ctx, k.DB, tenant)
	k.TellPrivately(ctx, []uint64{user}, "You were taken out of a personal tenant", "You are no longer in the personal tenant "+name+". What you made there stays with those who are, and you get a copy of it: we write to you as soon as it is ready.")
	k.TellSide(ctx, tenant, user, "Somebody was taken out of your personal tenant", k.nameOf(ctx, user)+" was taken out of the personal tenant "+name+".")
}

const day = "January 2"

// TellCloses tells people that the personal side they are in closes.
func (k Keeper) TellCloses(ctx context.Context, t identity.Tenant, people []uint64, at time.Time) {
	who := k.nameOf(ctx, t.PersonalOf)
	k.TellPrivately(ctx, people, "A personal tenant you are in will be closed",
		who+" closes the personal tenant "+t.Name+" on "+at.Format(day)+". Until then everything is as it was. After that nobody can open it.\n\nWhat you made there is put together for you when it closes, and you have 14 days to fetch it. You can also take your things sooner, or leave, in Account › Tenants. If you want to go on with it, ask "+who+" to hand it over to you.")
}

// TellKept tells the others that a personal side stays after all.
func (k Keeper) TellKept(ctx context.Context, tenant, user uint64) {
	k.TellSide(ctx, tenant, user, "A personal tenant is not closed after all", k.nameOf(ctx, user)+" keeps the personal tenant "+identity.TenantName(ctx, k.DB, tenant)+". Everything is as it was.")
}

// TellClosed tells whose a personal side was, and those who were in it, that
// it closed.
func (k Keeper) TellClosed(ctx context.Context, t identity.Tenant, people []uint64) {
	k.TellPrivately(ctx, []uint64{t.PersonalOf}, "Your personal tenant is closed", "Your personal tenant "+t.Name+" is closed. You can bring it back, with everybody who was in it, in Account › Tenants for 60 days. Then all of it is removed for good.")
	k.TellPrivately(ctx, people, "A personal tenant you were in is closed", "The personal tenant "+t.Name+" is closed. What you made there is yours to fetch for 14 days, in Account › Tenants.")
}

// TellParting tells somebody that what they made in a personal side they are
// no longer in is ready, or cannot be had.
func (k Keeper) TellParting(ctx context.Context, e identity.Export, ok bool) {
	if !ok {
		k.TellPrivately(ctx, []uint64{e.UserID}, "What you made could not be put together", "We could not put together what you made in the personal tenant "+e.Title+". Tell whoever runs Axiom: it is still there.")
		return
	}
	k.TellPrivately(ctx, []uint64{e.UserID}, "What you made is ready for you", "What you made in the personal tenant "+e.Title+" is ready as one download that opens without Axiom. Fetch it in Account › Tenants by "+e.Until().Format(day)+"; then it is removed.")
}

// TellPrivately mails those of users who have a private address, without
// waiting.
func (k Keeper) TellPrivately(ctx context.Context, users []uint64, subject, body string) {
	var rows []identity.PrivateAddress
	if err := k.DB.WithContext(ctx).Where("user_id IN ? AND address <> ''", users).Find(&rows).Error; err != nil {
		privateLog.Error(ctx, err, "private addresses were not read, so nobody was told: %s", subject)
		return
	}
	for _, row := range rows {
		k.mailLater(ctx, row.Address, subject, body)
	}
}

// Reach is TellPrivately that waits, and gives how many of them the mail went
// out to: for what must not go on when nobody can be told.
func (k Keeper) Reach(ctx context.Context, users []uint64, subject, body string) (reached int) {
	var rows []identity.PrivateAddress
	if err := k.DB.WithContext(ctx).Where("user_id IN ? AND address <> ''", users).Find(&rows).Error; err != nil {
		privateLog.Error(ctx, err, "private addresses were not read, so nobody was told: %s", subject)
		return 0
	}
	for _, row := range rows {
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		if err := k.Send(ctx, Letter{To: row.Address, Subject: subject, Body: body}); err != nil {
			privateLog.Warn(ctx, "somebody was not told by mail: %s: %v", subject, err)
		} else {
			reached++
		}
		cancel()
	}
	return reached
}

// TellAccounts mails users at the address of their account, without waiting:
// for what concerns a tenant's Owners as such.
func (k Keeper) TellAccounts(ctx context.Context, users []uint64, subject, body string) {
	var rows []identity.User
	if err := k.DB.WithContext(ctx).Select("id", "email").Where("id IN ? AND email <> '' AND disabled = ?", users, false).Find(&rows).Error; err != nil {
		privateLog.Error(ctx, err, "accounts were not read, so nobody was told: %s", subject)
		return
	}
	for _, u := range rows {
		k.mailLater(ctx, u.Email, subject, body)
	}
}

func (k Keeper) mailLater(ctx context.Context, to, subject, body string) {
	ctx = context.WithoutCancel(ctx)
	go func() {
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		if err := k.Send(ctx, Letter{To: to, Subject: subject, Body: body}); err != nil {
			privateLog.Warn(ctx, "somebody was not told by mail: %s: %v", subject, err)
		}
	}()
}
