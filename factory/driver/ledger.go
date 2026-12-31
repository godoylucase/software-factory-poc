package driver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The Run Ledger is the record of what a Run did, kept in the commits of the
// Driver on the branch of the Run: their subject Refs #<x> and their
// trailers. This file is the only one that writes it (record) and the only
// one that reads it (ReadLedger): git is where the state lives, and the
// Ledger adds none of its own.

// The trailers of the commits of the Driver.
const (
	// TrailerRun carries the issue of the Run on every commit of the Driver:
	// a commit without it on the branch of a Run is not of the Driver.
	TrailerRun = "Factory-Run"
	// trailerReview carries reviewDone on the commit that ends the review.
	trailerReview = "Factory-Review"
	// trailerBehaviorChange carries each Behavior Change of the Implementer.
	trailerBehaviorChange = "Behavior-Change"
	// trailerDecision carries each Autonomous Decision of the Implementer, as
	// a JSON object in one line.
	trailerDecision = "Autonomous-Decision"
	// trailerDecisionCount carries how many Autonomous Decisions the commit
	// records, 0 included: a commit of the Driver without it is of a previous
	// Driver, which did not record them.
	trailerDecisionCount = "Autonomous-Decision-Count"
)

// reviewDone is the value of the Factory-Review trailer.
const reviewDone = "done"

// refsSubject matches the subject of a commit of the Driver: Refs #<x>,
// where x is the issue of the Run or one of its tickets.
var refsSubject = regexp.MustCompile(`^Refs #([0-9]+)([^0-9]|$)`)

// ledgerEntry is a commit of the Driver to record. The Stage writes the
// human text (subject and body); the Ledger owns the prefix Refs #<ref>: and
// the trailers.
type ledgerEntry struct {
	// ref is the issue of the subject: the issue of the Run or a ticket.
	ref     int
	subject string
	body    string
	// changes are the Behavior Changes the commit declares.
	changes []behaviorChange
	// origin is the Stage whose accepted Report the decisions come from.
	origin Stage
	// decisions are the Autonomous Decisions the commit records.
	decisions []autonomousDecision
	// review says that the commit ends the review: Factory-Review: done.
	review bool
}

// decisionTrailer is the value of an Autonomous-Decision: trailer: the four
// data and the origin of the decision.
type decisionTrailer struct {
	Origin    Stage  `json:"origin"`
	Decision  string `json:"decision"`
	Chosen    string `json:"chosen"`
	Discarded string `json:"discarded"`
	Reason    string `json:"reason"`
}

// message is the message of the commit of entry for the Run of run:
// Refs #<ref>: <subject>, the body, Factory-Run: <run>, a Behavior-Change:
// trailer for each Behavior Change, in one line, Autonomous-Decision-Count
// and an Autonomous-Decision: trailer for each decision, and Factory-Review:
// done when entry ends the review.
func (e ledgerEntry) message(run int) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "Refs #%d: %s\n\n", e.ref, oneLine(e.subject))
	if body := strings.TrimSpace(e.body); body != "" {
		fmt.Fprintf(&b, "%s\n\n", body)
	}
	fmt.Fprintf(&b, "%s: %d\n", TrailerRun, run)
	for _, bc := range e.changes {
		fmt.Fprintf(&b, "%s: %s\n", trailerBehaviorChange, oneLine(bc.Description))
	}
	fmt.Fprintf(&b, "%s: %d\n", trailerDecisionCount, len(e.decisions))
	for _, d := range e.decisions {
		value, err := decisionValue(e.origin, d)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%s: %s\n", trailerDecision, value)
	}
	if e.review {
		fmt.Fprintf(&b, "%s: %s\n", trailerReview, reviewDone)
	}
	return b.String(), nil
}

// decisionValue is d from origin as the value of its trailer: a JSON object
// in one line, which keeps the text as it was written except its line
// breaks, each one a space.
func decisionValue(origin Stage, d autonomousDecision) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(decisionTrailer{
		Origin:    origin,
		Decision:  withoutLineBreaks(d.Decision),
		Chosen:    withoutLineBreaks(d.Chosen),
		Discarded: withoutLineBreaks(d.Discarded),
		Reason:    withoutLineBreaks(d.Reason),
	})
	if err != nil {
		return "", fmt.Errorf("no se pudo serializar una Autonomous Decision: %w", err)
	}
	return strings.TrimSpace(b.String()), nil
}

// lineBreaks turns each line break into a space.
var lineBreaks = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

// withoutLineBreaks is s, trimmed, with each line break turned into a space.
func withoutLineBreaks(s string) string {
	return lineBreaks.Replace(strings.TrimSpace(s))
}

// recorded are the Autonomous Decisions of e as the Run Ledger keeps them:
// what ReadLedger reads back from its commit.
func (e ledgerEntry) recorded() []RecordedDecision {
	out := make([]RecordedDecision, 0, len(e.decisions))
	for _, d := range e.decisions {
		out = append(out, RecordedDecision{
			Ticket: e.ref, Origin: e.origin,
			Decision: withoutLineBreaks(d.Decision), Chosen: withoutLineBreaks(d.Chosen),
			Discarded: withoutLineBreaks(d.Discarded), Reason: withoutLineBreaks(d.Reason),
		})
	}
	return out
}

// record commits everything in worktree as entry of the Run Ledger of the
// Run, and copies its Autonomous Decisions to the Run Summary once committed:
// each commit is recorded once, so a Resume does not copy them again. A
// record without a diff is an empty commit.
func (r *run) record(ctx context.Context, worktree string, entry ledgerEntry) error {
	if err := git(ctx, worktree, "add", "--all"); err != nil {
		return fmt.Errorf("no se pudo preparar el commit: %w", err)
	}
	cmd := exec.CommandContext(ctx, "git", "commit", "--quiet", "--allow-empty", "--file", "-")
	cmd.Dir = worktree
	message, err := entry.message(r.issue.Number)
	if err != nil {
		return err
	}
	cmd.Stdin = strings.NewReader(message)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("no se pudo commitear: %w: %s", err, strings.TrimSpace(string(out)))
	}
	r.gates.committed(ctx, worktree)
	if len(entry.decisions) > 0 {
		r.summary.decided(entry.recorded())
	}
	return nil
}

// Ledger is a snapshot of the Run Ledger of a Run: what its commits of the
// Driver between the base branch and a head say.
type Ledger struct {
	// Commits are the commits of the Driver by the issue of their subject
	// (the issue of the Run or a ticket), the newest first.
	Commits map[int][]LedgerCommit
	// Implemented says that the issue of the Run has its implementation: a
	// commit Refs #<issue> without Factory-Review.
	Implemented bool
	// Reviewed says that the issue of the Run has its review: a commit
	// Refs #<issue> with Factory-Review: done.
	Reviewed bool
	// BehaviorChanges are the Behavior Changes of the commits, in the order
	// of git log.
	BehaviorChanges []string
	// Decisions are the Autonomous Decisions of the commits, the oldest
	// first.
	Decisions []RecordedDecision
	// Unrecorded says that a commit of the Driver does not carry the record
	// of the Autonomous Decisions: it is of a previous Driver, which did not
	// record them.
	Unrecorded bool
}

// RecordedDecision is an Autonomous Decision of the Run Ledger: its four
// data, as they were written except their line breaks, the ticket of its
// commit and the Stage whose Report declared it.
type RecordedDecision struct {
	Ticket    int
	Origin    Stage
	Decision  string
	Chosen    string
	Discarded string
	Reason    string
}

// LedgerCommit is a commit of the Run Ledger.
type LedgerCommit struct {
	// SHA is the short hash of the commit.
	SHA     string
	Subject string
}

// ledgerFormat is one record per commit of git log: its short hash, its
// Factory-Run, Factory-Review, Behavior-Change, Autonomous-Decision-Count
// and Autonomous-Decision trailers and its subject, separated by the unit
// separator and ended by the record separator.
const ledgerFormat = "--format=%h%x1f" +
	"%(trailers:key=" + TrailerRun + ",valueonly,separator=%x2C)%x1f" +
	"%(trailers:key=" + trailerReview + ",valueonly,separator=%x2C)%x1f" +
	"%(trailers:key=" + trailerBehaviorChange + ",valueonly,separator=%x1d)%x1f" +
	"%(trailers:key=" + trailerDecisionCount + ",valueonly,separator=%x2C)%x1f" +
	"%(trailers:key=" + trailerDecision + ",valueonly,separator=%x1d)%x1f" +
	"%s%x1e"

// The fields of a record of ledgerFormat.
const (
	fieldSHA = iota
	fieldRun
	fieldReview
	fieldBehaviorChanges
	fieldDecisionCount
	fieldDecisions
	fieldSubject
	ledgerFields
)

// ReadLedger reads the Run Ledger of the Run of issue in the repo at dir:
// the commits of base..head whose Factory-Run is issue and whose subject is
// Refs #<x>. base is the ref of the base branch; if it does not exist in the
// repo, it reads all of head. If head is base, the snapshot is empty.
func ReadLedger(ctx context.Context, dir, base string, issue int, head string) (Ledger, error) {
	var l Ledger
	if head == base {
		return l, nil
	}
	revs := head
	if git(ctx, dir, "rev-parse", "--verify", "--quiet", base+"^{commit}") == nil {
		revs = base + ".." + head
	}
	out, err := gitOutput(ctx, dir, "log", ledgerFormat, revs, "--")
	if err != nil {
		return Ledger{}, fmt.Errorf("no se pudieron leer los commits de %s: %w", head, err)
	}
	run := strconv.Itoa(issue)
	// newest are the decisions of each commit, the newest commit first.
	var newest [][]RecordedDecision
	for record := range strings.SplitSeq(out, "\x1e") {
		parts := strings.SplitN(strings.TrimSpace(record), "\x1f", ledgerFields)
		if len(parts) != ledgerFields || parts[fieldRun] != run {
			continue
		}
		subject := parts[fieldSubject]
		m := refsSubject.FindStringSubmatch(subject)
		if m == nil {
			continue
		}
		ref, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		if l.Commits == nil {
			l.Commits = map[int][]LedgerCommit{}
		}
		l.Commits[ref] = append(l.Commits[ref], LedgerCommit{SHA: parts[fieldSHA], Subject: subject})
		switch {
		case ref != issue:
		case parts[fieldReview] == reviewDone:
			l.Reviewed = true
		case parts[fieldReview] == "":
			l.Implemented = true
		}
		for bc := range strings.SplitSeq(parts[fieldBehaviorChanges], "\x1d") {
			if bc = strings.TrimSpace(bc); bc != "" {
				l.BehaviorChanges = append(l.BehaviorChanges, bc)
			}
		}
		if parts[fieldDecisionCount] == "" {
			l.Unrecorded = true
		}
		newest = append(newest, readDecisions(ref, parts[fieldDecisions]))
	}
	for _, decisions := range slices.Backward(newest) {
		l.Decisions = append(l.Decisions, decisions...)
	}
	return l, nil
}

// readDecisions reads the Autonomous-Decision: trailers of a commit of ref,
// joined by the group separator. A value that is not the JSON the Ledger
// writes keeps its whole text as what had to be decided.
func readDecisions(ref int, values string) []RecordedDecision {
	var out []RecordedDecision
	for value := range strings.SplitSeq(values, "\x1d") {
		if value = strings.TrimSpace(value); value == "" {
			continue
		}
		var t decisionTrailer
		if err := json.Unmarshal([]byte(value), &t); err != nil {
			out = append(out, RecordedDecision{Ticket: ref, Decision: value})
			continue
		}
		out = append(out, RecordedDecision{
			Ticket: ref, Origin: t.Origin,
			Decision: t.Decision, Chosen: t.Chosen, Discarded: t.Discarded, Reason: t.Reason,
		})
	}
	return out
}
