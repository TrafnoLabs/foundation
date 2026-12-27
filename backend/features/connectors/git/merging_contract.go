package git

import "github.com/SgtFlame/foundation/backend/features/connectors"

// The operations and events of forge 393f. A type whose host has none of
// one answers notSupported.

const (
	exampleHead   = "5b1f0c2e9d8a7b6c5d4e3f2a1b0c9d8e7f6a5b4c"
	exampleBase   = "9fceb02d0ae598e95dc970b74767f19372d61af8"
	exampleMerged = "7d8e9f0a1b2c3d4e5f60718293a4b5c6d7e8f901"
)

const numberArg = `"number":{"type":"integer","description":"The pull request's number"}`

const keyArg = `"key":{"type":"string","description":"An idempotency key, such as the command or run id: calls with the same key do it once"}`

func logOperation(ref string) connectors.Operation {
	return connectors.Operation{
		ID: "log", Title: "Read the history", Description: "Lists the commits a branch, tag or commit holds, newest first, a page at a time (next gives the cursor for the following page): what each says, who made it, when, and the commits it follows. With path, only those that changed that file or folder.",
		Effect: connectors.EffectRead,
		Args: j(`{"type":"object","properties":{` + ref + `,
  "path":{"type":"string","description":"Only commits that changed this file, or something in this folder"},
  "cursor":{"type":"string","description":"The next of the previous page"},
  "limit":{"type":"integer","minimum":1,"maximum":50,"description":"The most commits in the page; 50 when left out"}},"required":["ref"]}`),
		Result: j(`{"type":"object","properties":{
  "commits":{"type":"array","description":"The commits, newest first","items":{"type":"object","properties":{
    "sha":{"type":"string","description":"The commit"},
    "message":{"type":"string","description":"Its whole message"},
    "author":{"type":"string","description":"Who made it"},
    "at":{"type":"string","description":"When, RFC 3339"},
    "parents":{"type":"array","items":{"type":"string"},"description":"The commits it follows: two for a merge"},
    "url":{"type":"string","description":"Its page at the host"}},"required":["sha","message","parents"]}},
  "next":{"type":"string","description":"The cursor of the next page; empty on the last"}},"required":["commits"]}`),
		Examples: []connectors.Example{{Args: j(`{"ref":"main","limit":1}`), Result: j(`{"commits":[{"sha":"` + exampleHead + `","message":"Publish: Castles in the air","author":"Ann","at":"2026-11-27T18:04:11Z","parents":["` + exampleBase + `"]}],"next":"` + exampleHead + `:2"}`)}},
		Errors:   []string{connectors.CodeNotFound, connectors.CodeInvalid, connectors.CodeAuth, connectors.CodeNotSupported, connectors.CodeRateLimited, connectors.CodeUnavailable},
	}
}

func mergeBaseOperation() connectors.Operation {
	return connectors.Operation{
		ID: "mergeBase", Title: "Find where two branches parted", Description: "Gives the newest commit that both a and b hold: what a merge of the two compares each side with. notFound when they have no commit in common.",
		Effect: connectors.EffectRead,
		Args: j(`{"type":"object","properties":{
  "a":{"type":"string","description":"A branch, tag or commit"},
  "b":{"type":"string","description":"Another"}},"required":["a","b"]}`),
		Result:   j(`{"type":"object","properties":{"sha":{"type":"string","description":"The commit both hold"}},"required":["sha"]}`),
		Examples: []connectors.Example{{Args: j(`{"a":"main","b":"docs/castles-in-the-air"}`), Result: j(`{"sha":"` + exampleBase + `"}`)}},
		Errors:   []string{connectors.CodeNotFound, connectors.CodeAuth, connectors.CodeNotSupported, connectors.CodeRateLimited, connectors.CodeUnavailable},
	}
}

func deleteBranchOperation() connectors.Operation {
	return connectors.Operation{
		ID: "deleteBranch", Title: "Delete a branch", Description: "Deletes a branch that is still at expectHead; one that moved is a conflict, since somebody added to it. Never the default branch. A branch already gone is no error (deleted false). Only a person may do this, never an agent or the chat.",
		Effect: connectors.EffectWrite, Destructive: true, Person: true,
		Args: j(`{"type":"object","properties":{
  "branch":{"type":"string","description":"The branch, without refs/heads/"},
  "expectHead":{"type":"string","description":"The commit it was at when the person looked"}},"required":["branch","expectHead"]}`),
		Result:   j(`{"type":"object","properties":{"deleted":{"type":"boolean","description":"False when there was no such branch"}},"required":["deleted"]}`),
		Examples: []connectors.Example{{Args: j(`{"branch":"docs/castles-in-the-air","expectHead":"` + exampleHead + `"}`), Result: j(`{"deleted":true}`)}},
		Errors:   []string{connectors.CodeConflict, connectors.CodeInvalid, connectors.CodeAuth, connectors.CodeNotSupported, connectors.CodeRateLimited, connectors.CodeUnavailable},
	}
}

const verdicts = `"verdict":{"type":"string","enum":["approved","changesRequested","commented"],"description":"approved, changesRequested (say what in body) or commented"}`

const reviewSchema = `{"type":"object","properties":{
  "id":{"type":"string","description":"The review's id"},
  "author":{"type":"string","description":"Who gave it"},
  "verdict":{"type":"string","enum":["approved","changesRequested","commented","dismissed"],"description":"Their verdict; dismissed when it no longer counts"},
  "body":{"type":"string","description":"What they said, Markdown"},
  "sha":{"type":"string","description":"The commit they looked at"},
  "at":{"type":"string","description":"When, RFC 3339"},
  "url":{"type":"string","description":"Its page at the host"}},"required":["id","verdict"]}`

const commentSchema = `{"type":"object","properties":{
  "id":{"type":"string","description":"The comment's id"},
  "author":{"type":"string","description":"Who wrote it"},
  "body":{"type":"string","description":"What it says, Markdown"},
  "path":{"type":"string","description":"The file it is about, when it is about one"},
  "line":{"type":"integer","description":"The line of the file as the pull request leaves it"},
  "replyTo":{"type":"string","description":"The comment it answers"},
  "at":{"type":"string","description":"When, RFC 3339"},
  "url":{"type":"string","description":"Its page at the host"}},"required":["id","body"]}`

const exampleReview = `{"id":"80","author":"ann","verdict":"approved","body":"Reads well.","sha":"` + exampleHead + `","at":"2026-11-27T19:00:00Z"}`

const exampleComment = `{"id":"91","author":"ann","body":"Which castle is this?","path":"www/content/code/20261127-castles/index.md","line":6,"at":"2026-11-27T18:55:00Z"}`

const exampleOpen = `{"number":7,"url":"https://github.com/acme/site/pull/7","state":"open","title":"Publish: Castles in the air","body":"A new post from Docs.","head":"docs/castles-in-the-air","base":"main","headSha":"` + exampleHead + `","updatedAt":"2026-11-27T18:30:00Z","author":"ann"}`

const exampleClosed = `{"number":7,"url":"https://github.com/acme/site/pull/7","state":"closed","title":"Publish: Castles in the air","head":"docs/castles-in-the-air","base":"main","headSha":"` + exampleHead + `","updatedAt":"2026-11-27T18:40:00Z","author":"ann"}`

func mergingOperations() []connectors.Operation {
	writes := []string{connectors.CodeNotFound, connectors.CodeInvalid, connectors.CodeAuth, connectors.CodeNotSupported, connectors.CodeRateLimited, connectors.CodeUnavailable}
	reads := []string{connectors.CodeNotFound, connectors.CodeAuth, connectors.CodeNotSupported, connectors.CodeRateLimited, connectors.CodeUnavailable}
	return []connectors.Operation{
		{
			ID: "updatePullRequest", Title: "Change a pull request", Description: "Changes a pull request's title, description or the branch it merges into; what is left out stays as it is.",
			Effect: connectors.EffectWrite,
			Args: j(`{"type":"object","properties":{` + numberArg + `,
  "title":{"type":"string","description":"Its new title"},
  "body":{"type":"string","description":"Its new description, Markdown"},
  "base":{"type":"string","description":"The branch to merge into instead"}},"required":["number"]}`),
			Result: j(pullRequest), Examples: []connectors.Example{{Args: j(`{"number":7,"body":"A new post from Docs."}`), Result: j(exampleOpen)}}, Errors: writes,
		},
		{
			ID: "closePullRequest", Title: "Close a pull request", Description: "Closes an open pull request without merging it; its branch stays. One already closed is given as it is, and one already merged is a conflict.",
			Effect: connectors.EffectWrite,
			Args:   j(`{"type":"object","properties":{` + numberArg + `},"required":["number"]}`),
			Result: j(pullRequest), Examples: []connectors.Example{{Args: j(`{"number":7}`), Result: j(exampleClosed)}}, Errors: append([]string{connectors.CodeConflict}, writes...),
		},
		{
			ID: "markReady", Title: "Mark a pull request ready", Description: "Marks a draft pull request ready for review; one that is no draft is given as it is.",
			Effect: connectors.EffectWrite,
			Args:   j(`{"type":"object","properties":{` + numberArg + `},"required":["number"]}`),
			Result: j(pullRequest), Examples: []connectors.Example{{Args: j(`{"number":7}`), Result: j(exampleOpen)}}, Errors: writes,
		},
		{
			ID: "listReviews", Title: "Read reviews and comments", Description: "Lists a pull request's reviews and its comments, oldest first: the general ones and those about a file or a line of it.",
			Effect: connectors.EffectRead,
			Args:   j(`{"type":"object","properties":{` + numberArg + `},"required":["number"]}`),
			Result: j(`{"type":"object","properties":{
  "reviews":{"type":"array","description":"The reviews, oldest first","items":` + reviewSchema + `},
  "comments":{"type":"array","description":"The comments, oldest first","items":` + commentSchema + `}},"required":["reviews","comments"]}`),
			Examples: []connectors.Example{{Args: j(`{"number":7}`), Result: j(`{"reviews":[` + exampleReview + `],"comments":[` + exampleComment + `]}`)}}, Errors: reads,
		},
		{
			ID: "comment", Title: "Comment on a pull request", Description: "Writes a comment on a pull request: about the whole of it, about a file (path), about a line of a file as the pull request leaves it (path and line), or as an answer to a comment about a file (replyTo).",
			Effect: connectors.EffectWrite, Key: "key",
			Args: j(`{"type":"object","properties":{` + numberArg + `,
  "body":{"type":"string","description":"The comment, Markdown"},
  "path":{"type":"string","description":"The file it is about"},
  "line":{"type":"integer","minimum":1,"description":"The line, one the pull request changed or shows beside a change"},
  "replyTo":{"type":"string","description":"The id of the comment about a file that it answers"},` + keyArg + `},"required":["number","body"]}`),
			Result: j(commentSchema), Examples: []connectors.Example{{Args: j(`{"number":7,"body":"Which castle is this?","path":"www/content/code/20261127-castles/index.md","line":6}`), Result: j(exampleComment)}}, Errors: writes,
		},
		{
			ID: "review", Title: "Review a pull request", Description: "Gives a verdict on a pull request: approved, changes requested, or a comment that decides nothing. With expectHead it is refused when there are commits the reviewer has not seen. A host may refuse a review of one's own pull request.",
			Effect: connectors.EffectWrite, Key: "key",
			Args: j(`{"type":"object","properties":{` + numberArg + `,` + verdicts + `,
  "body":{"type":"string","description":"What the reviewer says, Markdown; needed unless it approves"},
  "expectHead":{"type":"string","description":"The commit that was looked at"},` + keyArg + `},"required":["number","verdict"]}`),
			Result: j(reviewSchema), Examples: []connectors.Example{{Args: j(`{"number":7,"verdict":"approved","body":"Reads well.","expectHead":"` + exampleHead + `"}`), Result: j(exampleReview)}}, Errors: append([]string{connectors.CodeConflict}, writes...),
		},
		{
			ID: "mergePullRequest", Title: "Merge a pull request", Description: "Merges a pull request into its base. expectHead is the commit the person looked at: when there are newer ones it is refused with what they are (conflict), and nothing is merged. While the host works on it the call fails as unavailable, to be tried again in a moment, which merges once. state is queued when the host merges it in a queue of its own. Only a person may do this, never an agent or the chat.",
			Effect: connectors.EffectWrite, Destructive: true, Person: true, Key: "key",
			Args: j(`{"type":"object","properties":{` + numberArg + `,
  "expectHead":{"type":"string","description":"The head commit the person looked at (headSha)"},
  "method":{"type":"string","enum":["merge","squash","rebase"],"description":"merge keeps every commit under a merge commit, squash makes one commit of them, rebase puts them on top of the base; merge when left out"},
  "title":{"type":"string","description":"The commit's title; the host's own when left out"},
  "message":{"type":"string","description":"The rest of the commit's message"},` + keyArg + `},"required":["number","expectHead"]}`),
			Result: j(`{"type":"object","properties":{` + numberArg + `,
  "state":{"type":"string","enum":["merged","queued"],"description":"merged, or queued when the host merges it in its turn"},
  "sha":{"type":"string","description":"The commit it made on the base, once merged"}},"required":["number","state"]}`),
			Examples: []connectors.Example{{Args: j(`{"number":7,"expectHead":"` + exampleHead + `","method":"squash","key":"press-7340033"}`), Result: j(`{"number":7,"state":"merged","sha":"` + exampleMerged + `"}`)}},
			Errors:   append([]string{connectors.CodeConflict}, writes...),
		},
	}
}

func reviewedEvent() connectors.EventDef {
	return connectors.EventDef{
		ID: EventReviewed, Title: "Pull request reviewed", Description: "Somebody reviewed a pull request or commented on it. Arrives where the host can reach Axiom's hook; otherwise the review is seen when the pull request is next read.",
		Payload: j(`{"type":"object","properties":{
  "repository":{"type":"string","description":"The repository, owner/name"},` + numberArg + `,
  "kind":{"type":"string","enum":["review","comment"],"description":"review or comment"},
  "id":{"type":"string","description":"The review's or comment's id"},
  "author":{"type":"string","description":"Who wrote it"},
  "verdict":{"type":"string","enum":["approved","changesRequested","commented","dismissed"],"description":"A review's verdict"},
  "body":{"type":"string","description":"What it says, Markdown"},
  "path":{"type":"string","description":"The file a comment is about"},
  "line":{"type":"integer","description":"The line it is about"},
  "url":{"type":"string","description":"Its page at the host"},
  "at":{"type":"string","description":"When, RFC 3339"}},"required":["number","kind","id","at"]}`),
		Example:  j(`{"repository":"acme/site","number":7,"kind":"review","id":"80","author":"ann","verdict":"approved","body":"Reads well.","at":"2026-11-27T19:00:00Z"}`),
		IDFields: []string{"number", "kind", "id", "at"},
		Delivery: []string{connectors.DeliveryCallback},
	}
}

func checkedEvent() connectors.EventDef {
	return connectors.EventDef{
		ID: EventChecked, Title: "Commit checked", Description: "A check of a commit, such as a build or a test run, began or ended. Arrives where the host can reach Axiom's hook; otherwise the checks are seen when the pull request is next read.",
		Payload: j(`{"type":"object","properties":{
  "repository":{"type":"string","description":"The repository, owner/name"},
  "sha":{"type":"string","description":"The commit"},
  "name":{"type":"string","description":"The check's name"},
  "state":{"type":"string","enum":["pending","passed","failed"],"description":"pending, passed or failed"},
  "url":{"type":"string","description":"Its page at the host"},
  "pullRequests":{"type":"array","items":{"type":"integer"},"description":"The open pull requests whose last commit it is, when the host names them"},
  "at":{"type":"string","description":"When, RFC 3339"}},"required":["sha","name","state","at"]}`),
		Example:  j(`{"repository":"acme/site","sha":"` + exampleHead + `","name":"build","state":"failed","url":"https://github.com/acme/site/actions/runs/1","pullRequests":[7],"at":"2026-11-27T18:12:00Z"}`),
		IDFields: []string{"sha", "name", "state", "at"},
		Delivery: []string{connectors.DeliveryCallback},
	}
}
