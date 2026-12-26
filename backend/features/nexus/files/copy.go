package files

import (
	"context"
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/records"
)

// Copy keeps a message's file again for a message of another channel, under
// an id of its own, since a file's bytes go with the message holding it
// (forge 26m-3). It counts against nobody's allowance: the tenant copies
// it, not the person who attached it. ok is false when there is no such file.
func (d Deps) Copy(ctx context.Context, tenant uint64, file, channel string) (records.FileRef, bool, error) {
	none := records.FileRef{}
	was, ok, err := d.entryOf(ctx, tenant, file)
	if err != nil {
		return none, false, err
	}
	content, ref, found, err := d.Files.Open(ctx, tenant, file)
	if err != nil || !found {
		return none, false, err
	}
	defer content.Close()
	user := was.User
	if !ok { // attached before files were kept for messages
		if user, _, err = d.Files.Uploader(ctx, tenant, file); err != nil {
			return none, false, err
		}
	}
	kv, err := d.bucketOf(ctx, tenant, true)
	if err != nil {
		return none, false, err
	}
	kept, err := d.Files.Put(ctx, tenant, user, ref.Name, ref.ContentType, content, max(ref.Size, 1))
	if err != nil {
		return none, false, err
	}
	now := d.now()
	raw, _ := json.Marshal(entry{FileRef: kept, Channel: channel, User: user, At: now, Next: now.Add(neverPosted)})
	if _, err := kv.Create(ctx, fileKey(kept.ID), raw); err != nil {
		_ = d.Files.Delete(context.WithoutCancel(ctx), tenant, kept.ID)
		return none, false, err
	}
	return kept, true, nil
}
