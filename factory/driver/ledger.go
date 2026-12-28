package driver

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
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
	// review says that the commit ends the review: Factory-Review: done.
	review bool
}

// message is the message of the commit of entry for the Run of run:
// Refs #<ref>: <subject>, the body, Factory-Run: <run>, a Behavior-Change:
// trailer for each Behavior Change, in one line, and Factory-Review: done
// when entry ends the review.
func (e ledgerEntry) message(run int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Refs #%d: %s\n\n", e.ref, oneLine(e.subject))
	if body := strings.TrimSpace(e.body); body != "" {
		fmt.Fprintf(&b, "%s\n\n", body)
	}
	fmt.Fprintf(&b, "%s: %d\n", TrailerRun, run)
	for _, bc := range e.changes {
		fmt.Fprintf(&b, "%s: %s\n", trailerBehaviorChange, oneLine(bc.Description))
	}
	if e.review {
		fmt.Fprintf(&b, "%s: %s\n", trailerReview, reviewDone)
	}
	return b.String()
}

// record commits everything in worktree as entry of the Run Ledger of the
// Run. A record without a diff is an empty commit.
func (r *run) record(ctx context.Context, worktree string, entry ledgerEntry) error {
	if err := git(ctx, worktree, "add", "--all"); err != nil {
		return fmt.Errorf("no se pudo preparar el commit: %w", err)
	}
	cmd := exec.CommandContext(ctx, "git", "commit", "--quiet", "--allow-empty", "--file", "-")
	cmd.Dir = worktree
	cmd.Stdin = strings.NewReader(entry.message(r.issue.Number))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("no se pudo commitear: %w: %s", err, strings.TrimSpace(string(out)))
	}
	r.gates.committed(ctx, worktree)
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
}

// LedgerCommit is a commit of the Run Ledger.
type LedgerCommit struct {
	// SHA is the short hash of the commit.
	SHA     string
	Subject string
}

// ledgerFormat is one record per commit of git log: its short hash, its
// Factory-Run, Factory-Review and Behavior-Change trailers and its subject,
// separated by the unit separator and ended by the record separator.
const ledgerFormat = "--format=%h%x1f" +
	"%(trailers:key=" + TrailerRun + ",valueonly,separator=%x2C)%x1f" +
	"%(trailers:key=" + trailerReview + ",valueonly,separator=%x2C)%x1f" +
	"%(trailers:key=" + trailerBehaviorChange + ",valueonly,separator=%x1d)%x1f" +
	"%s%x1e"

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
	for record := range strings.SplitSeq(out, "\x1e") {
		parts := strings.SplitN(strings.TrimSpace(record), "\x1f", 5)
		if len(parts) != 5 || parts[1] != run {
			continue
		}
		subject := parts[4]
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
		l.Commits[ref] = append(l.Commits[ref], LedgerCommit{SHA: parts[0], Subject: subject})
		switch {
		case ref != issue:
		case parts[2] == reviewDone:
			l.Reviewed = true
		case parts[2] == "":
			l.Implemented = true
		}
		for bc := range strings.SplitSeq(parts[3], "\x1d") {
			if bc = strings.TrimSpace(bc); bc != "" {
				l.BehaviorChanges = append(l.BehaviorChanges, bc)
			}
		}
	}
	return l, nil
}
