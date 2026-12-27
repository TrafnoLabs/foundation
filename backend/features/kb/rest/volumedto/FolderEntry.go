package volumedto

import "github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"

type FolderEntry struct {
	Name     string `json:"name"`
	IsVolume bool   `json:"isVolume"`
	Class    string `json:"class,omitempty"`  // a Volume's data class
	Closed   bool   `json:"closed,omitempty"` // a Volume closed to AI (forge 81c-1)
}

func FolderEntryFrom(entry volumeservice.FolderEntry) FolderEntry {
	return FolderEntry{Name: entry.Name, IsVolume: entry.IsVolume, Class: string(entry.Class), Closed: entry.Closed}
}
