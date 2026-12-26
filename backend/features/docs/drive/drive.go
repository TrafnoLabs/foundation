// Package drive is Google Docs import (forge 35d-2): the docs.drive@1
// contract (list a person's documents, export one as a Word file into the
// tenant's file store; since forge 81a-4 list a folder by its link and
// download any of its files) and the docs.google connector type on the Google
// Drive API (v3), signed in with Google through the connection's OAuth
// sign-in. The Docs app imports an exported file with importFile, so a
// Google document is read as any Word document is: in a limited child.
package drive

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	oauthproviders "github.com/SgtFlame/foundation/backend/features/connectors/oauth/providers"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

const (
	ContractID  = "docs.drive"
	ContractRef = "docs.drive@1"
	TypeID      = "docs.google"
	source      = "docs"
)

// DocxType is the media type Drive exports a Google document as.
const DocxType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"

// MaxExportBytes is the most an export may be: Drive's own limit.
const MaxExportBytes = 10 << 20

// MaxDownloadBytes is the most one downloaded file may be: more than any
// file Axiom reads.
const MaxDownloadBytes = 64 << 20

// MaxFolderFiles is how many files a folder is listed to, its subfolders'
// with them.
const MaxFolderFiles = 1000

const fileSchema = `{"type":"object","description":"A document in the account's Drive","properties":{
  "id":{"type":"string","description":"Drive's id for the document"},
  "name":{"type":"string","description":"Its title"},
  "modified":{"type":"string","description":"When it last changed, RFC 3339"}},"required":["id","name","modified"]}`

const storedSchema = `{"type":"object","description":"A file in the tenant's file store, as a file field holds it, uploaded by the caller","properties":{
  "id":{"type":"string","description":"The file's id"},
  "name":{"type":"string","description":"Its name"},
  "size":{"type":"integer","description":"Its size in bytes"},
  "contentType":{"type":"string","description":"Its media type"}},"required":["id"]}`

// Contract is docs.drive@1.
func Contract() connectors.Contract {
	return connectors.Contract{
		ID: ContractID, Version: 1,
		Meta: connectors.Meta{Title: "Documents in a drive", Description: "Lists the documents in a person's online drive, or a folder of it by its link, and takes a document as a Word file (.docx), or a file as it is, into the tenant's file store, for the Docs app to import as a page or the writing app as a book.", Tags: []string{"docs", "drive", "import", "google"}},
		Operations: []connectors.Operation{
			{
				ID: "list", Title: "List documents", Description: "Lists the account's documents (not in the trash), the most recently changed first, a page at a time; a query keeps those whose title contains it.",
				Effect: connectors.EffectRead,
				Args: json.RawMessage(`{"type":"object","properties":{
  "query":{"type":"string","description":"Words the title must contain; every document when left out"},
  "cursor":{"type":"string","description":"The cursor a previous page gave, for the next page"},
  "limit":{"type":"integer","minimum":1,"maximum":100,"description":"At most this many on a page; 50 when left out"}}}`),
				Result: json.RawMessage(`{"type":"object","properties":{
  "files":{"type":"array","description":"The documents on this page","items":` + fileSchema + `},
  "cursor":{"type":"string","description":"The next page's cursor; empty on the last page"}},"required":["files"]}`),
				Examples: []connectors.Example{{
					Args:   json.RawMessage(`{"query":"handbook"}`),
					Result: json.RawMessage(`{"files":[{"id":"1AbCdEf","name":"Team handbook","modified":"2026-11-20T09:30:00Z"}],"cursor":""}`),
				}},
				Errors: []string{connectors.CodeAuth, connectors.CodeInvalid, connectors.CodeRateLimited, connectors.CodeUnavailable},
			},
			{
				ID: "exportDocx", Title: "Export a document as Word", Description: "Exports one document as a Word file (.docx) into the tenant's file store as a file the caller uploaded, giving it with the document's title and when it last changed; at most 10 MB, Drive's limit.",
				Effect: connectors.EffectRead,
				Args: json.RawMessage(`{"type":"object","properties":{
  "fileId":{"type":"string","description":"The document's id, from list"}},"required":["fileId"]}`),
				Result: json.RawMessage(`{"type":"object","properties":{
  "file":` + storedSchema + `,
  "name":{"type":"string","description":"The document's title"},
  "modified":{"type":"string","description":"When it last changed, RFC 3339"}},"required":["file","name"]}`),
				Examples: []connectors.Example{{
					Args:   json.RawMessage(`{"fileId":"1AbCdEf"}`),
					Result: json.RawMessage(`{"file":{"id":"f-1","name":"Team handbook.docx","size":48211,"contentType":"` + DocxType + `"},"name":"Team handbook","modified":"2026-11-20T09:30:00Z"}`),
				}},
				Errors: []string{connectors.CodeAuth, connectors.CodeNotFound, connectors.CodeInvalid, connectors.CodeRateLimited, connectors.CodeUnavailable},
			},
			{
				ID: "listFolder", Title: "List a folder", Description: "Lists what is in a folder of the drive and in every folder under it, at most 1,000 files, given the folder's link as a person copies it or its id; a link to one file gives that file. It only lists: download takes a file.",
				Effect: connectors.EffectRead,
				Args: json.RawMessage(`{"type":"object","properties":{
  "folder":{"type":"string","description":"The folder's link, such as https://drive.google.com/drive/folders/<id>, or its id"}},"required":["folder"]}`),
				Result: json.RawMessage(`{"type":"object","properties":{
  "id":{"type":"string","description":"The folder's id"},
  "name":{"type":"string","description":"The folder's name"},
  "files":{"type":"array","description":"Its files, those of its folders after its own, by name","items":{"type":"object","description":"A file in the folder","properties":{
    "id":{"type":"string","description":"Drive's id for the file, for download"},
    "name":{"type":"string","description":"Its name as download gives it, a Google document's ending in .docx"},
    "folder":{"type":"string","description":"The folders it is in under the one listed, such as Book One/Drafts; empty for none"},
    "kind":{"type":"string","enum":["document","file","other"],"description":"A Google document, a file, or something that cannot be downloaded, such as a spreadsheet or a form"},
    "size":{"type":"integer","description":"Its size in bytes; 0 when Drive does not say, as for Google documents"},
    "modified":{"type":"string","description":"When it last changed, RFC 3339"}},"required":["id","name","folder","kind"]}},
  "more":{"type":"boolean","description":"Whether it holds more than was listed"}},"required":["id","name","files"]}`),
				Examples: []connectors.Example{{
					Args:   json.RawMessage(`{"folder":"https://drive.google.com/drive/folders/1AbCdEfGhIjK"}`),
					Result: json.RawMessage(`{"id":"1AbCdEfGhIjK","name":"Harbour","files":[{"id":"1XyZ","name":"Chapter 1.docx","folder":"Book One","kind":"document","size":0,"modified":"2026-11-20T09:30:00Z"}],"more":false}`),
				}},
				Errors: []string{connectors.CodeAuth, connectors.CodeNotFound, connectors.CodeInvalid, connectors.CodeRateLimited, connectors.CodeUnavailable},
			},
			{
				ID: "download", Title: "Download a file", Description: "Takes a copy of one file into the tenant's file store as a file the caller uploaded: a Google document as a Word file (at most 10 MB, Drive's limit), any other file as it is (at most 64 MB). A spreadsheet, a form and the like cannot be taken.",
				Effect: connectors.EffectRead,
				Args: json.RawMessage(`{"type":"object","properties":{
  "fileId":{"type":"string","description":"The file's id, from listFolder"}},"required":["fileId"]}`),
				Result: json.RawMessage(`{"type":"object","properties":{
  "file":` + storedSchema + `,
  "name":{"type":"string","description":"The file's name"},
  "modified":{"type":"string","description":"When it last changed, RFC 3339"}},"required":["file","name"]}`),
				Examples: []connectors.Example{{
					Args:   json.RawMessage(`{"fileId":"1XyZ"}`),
					Result: json.RawMessage(`{"file":{"id":"f-2","name":"Chapter 1.docx","size":21044,"contentType":"` + DocxType + `"},"name":"Chapter 1.docx","modified":"2026-11-20T09:30:00Z"}`),
				}},
				Errors: []string{connectors.CodeAuth, connectors.CodeNotFound, connectors.CodeInvalid, connectors.CodeRateLimited, connectors.CodeUnavailable},
			},
			{
				ID: "check", Title: "Check the drive", Description: "Reports whether the connection reaches the drive, with the account it is signed in as.",
				Effect:   connectors.EffectRead,
				Args:     json.RawMessage(`{"type":"object","properties":{}}`),
				Result:   json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean","description":"Always true; otherwise an error"},"account":{"type":"string","description":"The account's email address"}},"required":["ok"]}`),
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"ok":true,"account":"ana@example.com"}`)}},
				Errors:   []string{connectors.CodeAuth, connectors.CodeUnavailable},
			},
		},
	}
}

// SettingsSchema is docs.google's settings: nothing but the sign-in.
const SettingsSchema = `{"type":"object","properties":{}}`

// Type is docs.google.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{ContractRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(SettingsSchema),
		OAuth: &connectors.OAuth{Provider: oauthproviders.Google, Scopes: []string{oauthproviders.GoogleDriveReadonly},
			Extra: map[string]string{"access_type": "offline", "prompt": "consent"}},
		Meta: connectors.Meta{Title: "Google Docs", Description: "The Google Docs of a Google account, signed in with Google (read only): implements docs.drive@1 on the Drive API, listing the account's documents or a folder by its link, and taking a document as a Word file, or a file as it is, for the Docs and writing apps to import.", Tags: []string{"docs", "google", "drive", "import", "workspace"}},
	}
}

// Contribute adds the contract and the type.
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, source, []connectors.Contract{Contract()}, []connectors.Type{Type()})
}
