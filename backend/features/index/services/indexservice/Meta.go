package indexservice

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// MetaVersion changes when chunking or the store changes, so every file is
// chunked again: 2 since the store keeps chunks without vectors (forge
// 64f-3).
const MetaVersion = 3

// Current tells whether a sidecar's file need not be indexed again for its
// version. Version 2 differs only in its table: a file indexed since models
// have their own is 3, so a server that goes back a release, which reads
// the table from before, indexes just those again (forge 099-073).
func (m Meta) Current() bool {
	return m.Version == MetaVersion || m.Version == 2
}

// Meta is the sidecar index record of one volume file, kept next to it in
// MetaFile(file). A chunk whose Hash is unchanged keeps its embedding.
type Meta struct {
	Version    int    `json:"version"`
	Model      string `json:"model"`
	Dimensions int    `json:"dimensions"`
	FileHash   string `json:"fileHash"`
	// KeywordOnly: some chunks have no vector yet (no AI key, or a failed
	// call), or the model policy kept the file's class from the
	// embedding model, so its chunks have no vectors and are found by
	// keywords alone (forge 64f-3); every reindex tries again
	KeywordOnly bool        `json:"keywordOnly,omitempty"`
	IndexedAt   time.Time   `json:"indexedAt"`
	Chunks      []MetaChunk `json:"chunks"`
}

type MetaChunk struct {
	Hash      string `json:"hash"` // SHA-256 of the chunk text, first 128 bits in hex
	Start     int    `json:"start"`
	End       int    `json:"end"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Heading   string `json:"heading,omitempty"`
	Page      int    `json:"page,omitempty"`    // of a PDF, from 1 (forge 84b-3)
	PageEnd   int    `json:"pageEnd,omitempty"` // the page it ends on
	Scan      bool   `json:"scan,omitempty"`    // a model read a page of it from its picture (forge 84c-2)
	Head      string `json:"head"`
	Tail      string `json:"tail"`
}

// MetaFile is the sidecar of file: ".<name>.index.json" in the same folder.
// Dotted names are never listed, like the volume marker.
func MetaFile(file string) string {
	return filepath.Join(filepath.Dir(file), "."+filepath.Base(file)+".index.json")
}

// SourceFile is the file a sidecar belongs to, or "" when name is not a sidecar.
func SourceFile(meta string) string {
	base := filepath.Base(meta)
	const suffix = ".index.json"
	if len(base) <= 1+len(suffix) || base[0] != '.' || base[len(base)-len(suffix):] != suffix {
		return ""
	}
	return filepath.Join(filepath.Dir(meta), base[1:len(base)-len(suffix)])
}

// ReadMeta reads file's sidecar; the error wraps fs.ErrNotExist when there is none.
func ReadMeta(file string) (Meta, error) {
	var meta Meta
	data, err := os.ReadFile(MetaFile(file))
	if err != nil {
		return meta, err
	}
	err = json.Unmarshal(data, &meta)
	return meta, err
}

// WriteMeta writes file's sidecar atomically through a dotted temp file.
func WriteMeta(file string, meta Meta) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	target := MetaFile(file)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
