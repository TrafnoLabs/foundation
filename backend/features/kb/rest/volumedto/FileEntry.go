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
	// Scan is how an AI model reads its scanned pages (forge 84c-2)
	Scan *ScanProgress `json:"scan,omitempty"`
}

// ScanProgress is how many of the pages asked for were read, which were given
// up, and why it stopped by itself or the last page was given up.
type ScanProgress struct {
	Active  bool   `json:"active"`
	Of      int    `json:"of"`
	Done    int    `json:"done"`
	Missed  string `json:"missed,omitempty"` // "3, 7 to 9"
	Message string `json:"message,omitempty"`
}

func FileEntryFrom(entry volumeservice.FileEntry) FileEntry {
	out := FileEntry{Name: entry.Name, Type: entry.Type, Size: entry.Size}
	if !entry.Modified.IsZero() {
		out.ModifiedAt = entry.Modified.UTC().Format(time.RFC3339)
	}
	if r := entry.Reading; r != nil {
		out.Reading = &FileReading{State: r.State, Message: r.Message, Pages: r.Pages, Unread: volumeservice.PageList(r.Unread)}
		if s := entry.Scan; s != nil {
			out.Reading.Scan = &ScanProgress{Active: s.Active, Of: s.Of, Done: s.Done, Missed: volumeservice.PageList(s.Missed), Message: s.Message}
		}
	}
	return out
}
