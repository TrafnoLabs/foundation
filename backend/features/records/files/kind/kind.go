// Package kind tells what an uploaded file is from its bytes, never from
// what the browser says (forge 45b-2, shared since forge 68v-1 by the
// public forms and the messages' files).
package kind

import (
	"bytes"
	"net/http"
	"path/filepath"
	"strings"
)

// Head is how many of a file's first bytes Of reads.
const Head = 512

// EPUB is a book's content type.
const EPUB = "application/epub+zip"

// ByExtension are the content types of files whose bytes do not tell them
// apart (Office documents are zip files, CSV is text).
var ByExtension = map[string]string{
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".csv":  "text/csv",
	".epub": EPUB,
}

// Of is a file's content type from its first bytes: sniffed
// (http.DetectContentType), as a video by its container, then by extension
// where the bytes are a zip or text.
func Of(name string, head []byte) string {
	if t := video(head); t != "" {
		return t
	}
	t := http.DetectContentType(head)
	if i := strings.IndexByte(t, ';'); i >= 0 {
		t = t[:i]
	}
	ext := strings.ToLower(filepath.Ext(name))
	if x, ok := ByExtension[ext]; ok && (t == "application/zip" || t == "text/plain" || t == "application/octet-stream") {
		if ext == ".csv" && t != "text/plain" {
			return t
		}
		if ext != ".csv" && t == "text/plain" {
			return t
		}
		return x
	}
	return t
}

// video tells an ISO media file by its brand, which DetectContentType
// knows only for some MP4s, and a QuickTime recording without one.
func video(head []byte) string {
	if len(head) < 12 {
		return ""
	}
	switch string(head[4:8]) {
	case "ftyp":
		switch brand := string(head[8:12]); {
		case brand == "qt  ":
			return "video/quicktime"
		case strings.HasPrefix(brand, "hei"), strings.HasPrefix(brand, "hev"), brand == "mif1", brand == "msf1":
			return "image/heic"
		case strings.HasPrefix(brand, "avi"):
			return "image/avif"
		case strings.HasPrefix(brand, "M4A"):
			return "audio/mp4"
		}
		return "video/mp4"
	case "moov", "mdat", "wide":
		return "video/quicktime"
	}
	return ""
}

// Markup tells whether text is markup a browser would run as a page or a
// picture: HTML, or an SVG, whose bytes sniff as plain text.
func Markup(name string, head []byte) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".svg", ".svgz", ".html", ".htm", ".xhtml", ".xht", ".mhtml":
		return true
	}
	h := bytes.ToLower(head)
	return bytes.Contains(h, []byte("<svg")) || bytes.Contains(h, []byte("<!doctype html"))
}
