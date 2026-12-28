package volumedto

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

type FileEntry struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Size       int64  `json:"size"`
	ModifiedAt string `json:"modifiedAt,omitempty"`
}

func FileEntryFrom(entry volumeservice.FileEntry) FileEntry {
	out := FileEntry{Name: entry.Name, Type: entry.Type, Size: entry.Size}
	if !entry.Modified.IsZero() {
		out.ModifiedAt = entry.Modified.UTC().Format(time.RFC3339)
	}
	return out
}
