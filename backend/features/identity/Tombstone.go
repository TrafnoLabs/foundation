package identity

import (
	"strconv"

	"gorm.io/gorm"
)

// goneName is the username of an account that was removed: nobody's, and
// one nobody can choose, since it names its own number.
func goneName(user uint64) string { return "deleted-" + strconv.FormatUint(user, 10) }

// Tombstone leaves of a person's account only its number (forge 88k-9b),
// so that what they wrote for others still reads as somebody's: DeletedName's.
// Their old username and address are free for anybody, and lead to nothing of
// theirs.
func Tombstone(tx *gorm.DB, user uint64) error {
	return tx.Model(&User{}).Where("id = ?", user).Updates(map[string]any{
		"username": goneName(user), "display_name": DeletedName, "email": "", "password_hash": "", "disabled": true, "last_tenant_id": 0,
		"policy_version": gorm.Expr("policy_version + 1"), "sign_in_method": "", "code_sign_ins": 0, "ask_method_after": nil, "avatar": "", "zone": "",
		"digest": DigestOff, "digest_day": 1, "wrong_codes": 0, "must_set_up": false, "secrets_notice_at": nil, "email_since": nil,
	}).Error
}

// StillNamed tells whether an account still says whose it was.
func StillNamed(tx *gorm.DB, user uint64) (bool, error) {
	var n int64
	err := tx.Model(&User{}).Where("id = ? AND (username <> ? OR display_name <> ? OR email <> '' OR password_hash <> '' OR avatar <> '' OR zone <> '')", user, goneName(user), DeletedName).Count(&n).Error
	return n > 0, err
}

// Removed is the users among ids whose accounts were removed.
func Removed(tx *gorm.DB, ids []uint64) ([]uint64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var out []uint64
	err := tx.Model(&Removal{}).Where("kind = ? AND state IN ? AND subject IN ?", RemovalPerson, []string{RemovalRunning, RemovalDone}, ids).Pluck("subject", &out).Error
	return out, err
}
