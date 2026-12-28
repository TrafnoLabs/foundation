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
	// Reading is how reading a PDF or Word file stands (forge 84b-3)
	Reading *FileReading `json:"reading,omitempty"`
}

// FileReading is a state of volumeservice's, why a file could not be read,
// how many pages it has, and which gave no text ("3, 7 to 9").
type FileReading struct {
	State   string `json:"state"`
	Message string `json:"message,omitempty"`
	Pages   int    `json:"pages,omitempty"`
	Unread  string `json:"unread,omitempty"`
}

func FileEntryFrom(entry volumeservice.FileEntry) FileEntry {
	out := FileEntry{Name: entry.Name, Type: entry.Type, Size: entry.Size}
	if !entry.Modified.IsZero() {
		out.ModifiedAt = entry.Modified.UTC().Format(time.RFC3339)
	}
	if r := entry.Reading; r != nil {
		out.Reading = &FileReading{State: r.State, Message: r.Message, Pages: r.Pages, Unread: volumeservice.PageList(r.Unread)}
	}
	return out
}
