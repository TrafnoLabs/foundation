package git

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/connectors"
)

// History, reviews and merging (forge 393f): what the types share of the
// operations a host may have beside reading, committing and opening pull
// requests.

// LogPage is the most commits log gives in one page.
const LogPage = 50

// Commit is one commit of log. An author's email address is not given:
// it is a person's, and nothing here needs it.
type Commit struct {
	SHA     string   `json:"sha"`
	Message string   `json:"message"`
	Author  string   `json:"author,omitempty"`
	At      string   `json:"at,omitempty"`
	Parents []string `json:"parents"`
	URL     string   `json:"url,omitempty"`
}

// Log is log's result.
type Log struct {
	Commits []Commit `json:"commits"`
	Next    string   `json:"next,omitempty"`
}

// Whether a pull request can merge.
const (
	MergeYes      = "yes"
	MergeConflict = "conflict"
	MergeBlocked  = "blocked" // the host's rules want something first
	MergeUnknown  = "unknown" // the host is still working it out
)

// States of a check, and of all of a commit's checks together (none when
// it has none, unknown when the connection may not read them).
const (
	CheckNone    = "none"
	CheckPending = "pending"
	CheckPassed  = "passed"
	CheckFailed  = "failed"
	CheckUnknown = "unknown"
)

// Verdicts of a review, and none and changesRequested of a pull request's
// reviews together.
const (
	Approved         = "approved"
	ChangesRequested = "changesRequested"
	Commented        = "commented"
	Dismissed        = "dismissed"
	ReviewNone       = "none"
)

// Ways to merge.
const (
	MethodMerge  = "merge"
	MethodSquash = "squash"
	MethodRebase = "rebase"
)

// Check is one check of a commit: a build, a test run.
type Check struct {
	Name  string `json:"name"`
	State string `json:"state"`
	URL   string `json:"url,omitempty"`
}

// Checks are a commit's checks and what they come to.
type Checks struct {
	State string  `json:"state"`
	Runs  []Check `json:"runs"`
}

// ChecksOf sums runs up: failed when one failed, else pending when one is
// not done, else passed; none without any.
func ChecksOf(runs []Check) *Checks {
	c := &Checks{State: CheckNone, Runs: runs}
	if c.Runs == nil {
		c.Runs = []Check{}
	}
	for _, r := range runs {
		switch {
		case r.State == CheckFailed:
			c.State = CheckFailed
		case r.State == CheckPending && c.State != CheckFailed:
			c.State = CheckPending
		case c.State == CheckNone:
			c.State = CheckPassed
		}
	}
	return c
}

// Review is somebody's verdict on a pull request.
type Review struct {
	ID      string `json:"id"`
	Author  string `json:"author,omitempty"`
	Verdict string `json:"verdict"`
	Body    string `json:"body,omitempty"`
	// SHA is the commit it was given on.
	SHA string `json:"sha,omitempty"`
	At  string `json:"at,omitempty"`
	URL string `json:"url,omitempty"`
}

// Comment is one comment on a pull request; Path and Line place it in a
// file, and ReplyTo names the comment it answers.
type Comment struct {
	ID      string `json:"id"`
	Author  string `json:"author,omitempty"`
	Body    string `json:"body"`
	Path    string `json:"path,omitempty"`
	Line    int    `json:"line,omitempty"`
	ReplyTo string `json:"replyTo,omitempty"`
	At      string `json:"at,omitempty"`
	URL     string `json:"url,omitempty"`
}

// Reviews is listReviews' result, both oldest first.
type Reviews struct {
	Reviews  []Review  `json:"reviews"`
	Comments []Comment `json:"comments"`
}

// ReviewState is what reviews, oldest first, come to: each person's last
// approval or request for changes counts, one dismissed does not, and a
// request for changes outweighs an approval.
func ReviewState(reviews []Review) string {
	last := map[string]string{}
	for _, r := range reviews {
		if r.Verdict != Commented {
			last[r.Author] = r.Verdict
		}
	}
	state := ReviewNone
	for _, v := range last {
		if v == ChangesRequested {
			return v
		}
		if v == Approved {
			state = v
		}
	}
	return state
}

// MergeArgs are mergePullRequest's arguments.
type MergeArgs struct {
	Number     int    `json:"number"`
	ExpectHead string `json:"expectHead"`
	Method     string `json:"method,omitempty"`
	Title      string `json:"title,omitempty"`
	Message    string `json:"message,omitempty"`
	Key        string `json:"key,omitempty"`
}

// Check checks the arguments and fills in the method.
func (a *MergeArgs) Check() error {
	if a.ExpectHead == "" {
		return connectors.Errorf(connectors.CodeInvalid, "say as expectHead which commit was looked at, so nothing newer is merged unseen")
	}
	if a.Method == "" {
		a.Method = MethodMerge
	}
	if !slices.Contains([]string{MethodMerge, MethodSquash, MethodRebase}, a.Method) {
		return connectors.Errorf(connectors.CodeInvalid, "method is merge, squash or rebase, not %q", a.Method)
	}
	return nil
}

// Merged is mergePullRequest's result: merged with the commit it made, or
// queued when the host merges it in its own turn.
type Merged struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	SHA    string `json:"sha,omitempty"`
}

// CommentArgs are comment's arguments.
type CommentArgs struct {
	Number  int    `json:"number"`
	Body    string `json:"body"`
	Path    string `json:"path,omitempty"`
	Line    int    `json:"line,omitempty"`
	ReplyTo string `json:"replyTo,omitempty"`
	Key     string `json:"key,omitempty"`
}

// Check checks the arguments.
func (a *CommentArgs) Check() error {
	switch {
	case strings.TrimSpace(a.Body) == "":
		return connectors.Errorf(connectors.CodeInvalid, "a comment needs words")
	case a.Line < 0 || a.Line > 0 && a.Path == "":
		return connectors.Errorf(connectors.CodeInvalid, "a line is a line of a file: give path with it")
	case a.ReplyTo != "" && a.Path != "":
		return connectors.Errorf(connectors.CodeInvalid, "an answer stands where the comment it answers does: leave path out")
	}
	if a.Path != "" {
		p, err := CleanPath(a.Path)
		a.Path = p
		return err
	}
	return nil
}

// ReviewArgs are review's arguments.
type ReviewArgs struct {
	Number     int    `json:"number"`
	Verdict    string `json:"verdict"`
	Body       string `json:"body,omitempty"`
	ExpectHead string `json:"expectHead,omitempty"`
	Key        string `json:"key,omitempty"`
}

// Check checks the arguments.
func (a *ReviewArgs) Check() error {
	switch a.Verdict {
	case Approved:
	case ChangesRequested, Commented:
		if strings.TrimSpace(a.Body) == "" {
			return connectors.Errorf(connectors.CodeInvalid, "say in body what should change, or what the comment is")
		}
	default:
		return connectors.Errorf(connectors.CodeInvalid, "verdict is approved, changesRequested or commented, not %q", a.Verdict)
	}
	return nil
}

// UpdateArgs are updatePullRequest's arguments; what is left out stays.
type UpdateArgs struct {
	Number int     `json:"number"`
	Title  *string `json:"title,omitempty"`
	Body   *string `json:"body,omitempty"`
	Base   *string `json:"base,omitempty"`
}

// Check checks the arguments.
func (a *UpdateArgs) Check() error {
	switch {
	case a.Title == nil && a.Body == nil && a.Base == nil:
		return connectors.Errorf(connectors.CodeInvalid, "say what to change: title, body or base")
	case a.Title != nil && strings.TrimSpace(*a.Title) == "":
		return connectors.Errorf(connectors.CodeInvalid, "a pull request needs a title")
	}
	if a.Base != nil {
		b, err := BranchName(*a.Base)
		a.Base = &b
		return err
	}
	return nil
}

// Reviewed is the payload of git.review's reviewed event.
type Reviewed struct {
	Repository string `json:"repository,omitempty"`
	Number     int    `json:"number"`
	Kind       string `json:"kind"` // review or comment
	ID         string `json:"id"`
	Author     string `json:"author,omitempty"`
	Verdict    string `json:"verdict,omitempty"`
	Body       string `json:"body,omitempty"`
	Path       string `json:"path,omitempty"`
	Line       int    `json:"line,omitempty"`
	URL        string `json:"url,omitempty"`
	At         string `json:"at"`
}

// Kinds of Reviewed.
const (
	KindReview  = "review"
	KindComment = "comment"
)

// Checked is the payload of git.review's checked event.
type Checked struct {
	Repository   string `json:"repository,omitempty"`
	SHA          string `json:"sha"`
	Name         string `json:"name"`
	State        string `json:"state"`
	URL          string `json:"url,omitempty"`
	PullRequests []int  `json:"pullRequests"`
	At           string `json:"at"`
}

// Moved is the refusal of a change to a branch that is no longer where it
// was looked at: titles are the first lines of the commits new since,
// newest first, and nil when the commit looked at is no longer in it.
func Moved(branch string, titles []string) *connectors.Error {
	if titles == nil {
		return connectors.Errorf(connectors.CodeConflict, "%s was rewritten since you looked at it: what you saw is no longer in it. Look again", branch).NotRetryable()
	}
	n := len(titles)
	names := make([]string, 0, 3)
	for _, t := range titles[:min(n, 3)] {
		names = append(names, fmt.Sprintf("%q", FirstLine(t)))
	}
	list, commits := strings.Join(names, ", "), "commits"
	if n > 3 {
		list += fmt.Sprintf(" and %d more", n-3)
	}
	if n == 1 {
		commits = "commit"
	}
	return connectors.Errorf(connectors.CodeConflict, "%s has %d new %s since you looked at it: %s. Look again before deciding", branch, n, commits, list).NotRetryable()
}

// FirstLine is a commit message's title.
func FirstLine(message string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(message), "\n")
	if r := []rune(line); len(r) > 80 {
		line = string(r[:79]) + "…"
	}
	return line
}

// Number reads the number argument of an operation about one pull
// request.
func Number(args json.RawMessage) (int, error) {
	var a struct{ Number int }
	if err := Unmarshal(args, &a); err != nil {
		return 0, err
	}
	if a.Number < 1 {
		return 0, connectors.Errorf(connectors.CodeInvalid, "say which pull request, by its number")
	}
	return a.Number, nil
}

// MergeTrees merges two snapshots (path → content id) file by file, from
// the one they both come from: a file changed on one side takes that
// side's, and one changed differently on both is a conflict, given by its
// path, in order, and left as ours has it.
func MergeTrees(from, ours, theirs map[string]string) (tree map[string]string, conflicts []string) {
	tree = map[string]string{}
	paths := map[string]bool{}
	for _, t := range []map[string]string{from, ours, theirs} {
		for p := range t {
			paths[p] = true
		}
	}
	for p := range paths {
		was, mine, other := from[p], ours[p], theirs[p]
		id := mine
		switch {
		case mine == was:
			id = other
		case other != was && other != mine:
			conflicts = append(conflicts, p)
		}
		if id != "" {
			tree[p] = id
		}
	}
	slices.Sort(conflicts)
	return tree, conflicts
}
