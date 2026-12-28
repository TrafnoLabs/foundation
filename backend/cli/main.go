/*
Copyright © 2026 NAME HERE <EMAIL ADDRESS>
*/
package main

import (
	"github.com/SgtFlame/foundation/backend/cli/cmd"
	"github.com/SgtFlame/foundation/backend/features/calendar/ical"
	"github.com/SgtFlame/foundation/backend/features/dashboards/chart"
	gamefiles "github.com/SgtFlame/foundation/backend/features/game/files"
	"github.com/SgtFlame/foundation/backend/features/text"
	"github.com/SgtFlame/foundation/backend/features/text/archive"
	"github.com/SgtFlame/foundation/backend/features/text/docx"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
	"github.com/SgtFlame/foundation/backend/features/text/pdfdoc"
	"github.com/SgtFlame/foundation/backend/features/text/pdfread"
	"github.com/SgtFlame/foundation/backend/features/text/picture"
	"github.com/SgtFlame/foundation/backend/features/text/receipt"
	"github.com/SgtFlame/foundation/backend/features/text/xlsx"
	"github.com/SgtFlame/foundation/backend/features/web/read"
)

func main() {
	// A child started to parse one meeting transcript, isolated from the
	// server (forge 18e): it reads stdin, writes stdout and exits
	if text.TranscriptChildRequested() {
		text.ServeTranscriptChild()
		return
	}
	// A child started to parse one .ics file (forge 28b)
	if ical.ChildRequested() {
		ical.ServeChild()
		return
	}
	// A child started to read one Word document (forge 35d-1)
	if docx.ChildRequested() {
		docx.ServeChild()
		return
	}
	// A child started to look at one file of a game (forge 393j-1)
	if gamefiles.ChildRequested() {
		gamefiles.ServeChild()
		return
	}
	// A child started to draw one chart as a PNG (forge 48b-1a)
	if chart.ChildRequested() {
		chart.ServeChild()
		return
	}
	// A child started to draw one document as a PDF (forge 55e)
	if pdfdoc.ChildRequested() {
		pdfdoc.ServeChild()
		return
	}
	// A child started to read one web page, feed or sitemap (forge 63l-1)
	if read.ChildRequested() {
		read.ServeChild()
		return
	}
	// A child started to take the files out of one zip (forge 81a-3)
	if archive.ChildRequested() {
		archive.ServeChild()
		return
	}
	// A child started to open one EPUB book (forge 81n-1)
	if epub.ChildRequested() {
		epub.ServeChild()
		return
	}
	// A child started to read one PDF, or draw a page of it (forge 84b-1)
	if pdfread.ChildRequested() {
		pdfread.ServeChild()
		return
	}
	// A child started to open one receipt, a photo or a PDF (forge 55f-2)
	if receipt.ChildRequested() {
		receipt.ServeChild()
		return
	}
	// A child started to resize one of a shop's pictures (forge 74a-2)
	if picture.ChildRequested() {
		picture.ServeChild()
		return
	}

	// A child started to read or write one Excel file (forge 80a-4)
	if xlsx.ChildRequested() {
		xlsx.ServeChild()
		return
	}
	cmd.Execute()
}
