package driver

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// factoryMark starts every comment of the Driver on an issue, whatever its
// marker.
const factoryMark = "<!-- factory:"

// associationsWithPermissions are the associations of the authors whose
// comments enter a Brief and whose marked comments count.
var associationsWithPermissions = []string{AssociationOwner, AssociationMember, AssociationCollaborator}

// issueComments is what the Briefs take from the comments of an issue.
type issueComments struct {
	// agreements are the comments with the agreements of the triage, in
	// order.
	agreements []Comment
	// answers are the questions and answers, as a Brief quotes them; empty
	// without questions.
	answers string
}

// commentsCache keeps what the Briefs take from the comments of each issue as
// this start read them from github, so the preflight and every Role work on
// the same spec and a comment left out is warned about once on log. The
// tickets of a Breakdown read it in parallel.
type commentsCache struct {
	github GitHub
	log    *runLog

	mu      sync.Mutex
	byIssue map[int]issueComments
}

// newCommentsCache returns an empty cache that reads the comments from gh and
// warns on log.
func newCommentsCache(gh GitHub, log *runLog) *commentsCache {
	return &commentsCache{github: gh, log: log, byIssue: map[int]issueComments{}}
}

// read returns what the Briefs take from the comments of issue, whose body is
// body. It reads them once per start, and warns about the comments it leaves
// out.
func (c *commentsCache) read(ctx context.Context, issue int, body string) (issueComments, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ic, ok := c.byIssue[issue]; ok {
		return ic, nil
	}
	comments, err := c.github.Comments(ctx, issue)
	if err != nil {
		return issueComments{}, err
	}
	ic := splitComments(ctx, c.log, issue, body, comments)
	c.byIssue[issue] = ic
	return ic, nil
}

// roundComments are the sections of the agreements of the triage and of the
// questions and answers of the Briefs of round; each one empty if there is
// nothing. The round of a ticket gets its own and the ones of the issue of
// the Run; any other, the ones of the issue and of every ticket.
func (r *run) roundComments(ctx context.Context, round attemptRound) (agreements, answers string, err error) {
	var issues []int
	switch {
	case round.ticket != nil:
		issues = []int{round.ticket.Number, r.issue.Number}
	case r.breakdown != nil:
		issues = slices.Concat([]int{r.issue.Number}, r.ticketNumbers())
	default:
		issues = []int{r.issue.Number}
	}
	agreed, answered := []string{agreementsIntro}, []string{answersIntro}
	for _, n := range issues {
		ic, err := r.comments.read(ctx, n, r.issueBody(n))
		if err != nil {
			return "", "", stageStopErr(round.stage,
				fmt.Sprintf("no se pudieron leer los comentarios del issue #%d, de donde salen los acuerdos del triage y las preguntas y respuestas del Brief: %v", n, err),
				fmt.Sprintf("volvé a correr `make factory ISSUE=%d` para retomar el Run", r.issue.Number))
		}
		heading := fmt.Sprintf("### Issue #%d", n)
		if q := ic.quotedAgreements(); q != "" {
			agreed = append(agreed, heading, q)
		}
		if ic.answers != "" {
			answered = append(answered, heading, ic.answers)
		}
	}
	return joinSection(agreed), joinSection(answered), nil
}

// joinSection joins parts, an intro and what follows it; empty if only the
// intro is there.
func joinSection(parts []string) string {
	if len(parts) == 1 {
		return ""
	}
	return strings.Join(parts, "\n\n")
}

// issueBody returns the body of the issue n, the one of the Run or a ticket
// of its Breakdown; empty if the Run does not know it.
func (r *run) issueBody(n int) string {
	if n == r.issue.Number {
		return r.issue.Body
	}
	if r.breakdown != nil {
		for _, sub := range r.breakdown.published {
			if sub.Number == n {
				return sub.Body
			}
		}
	}
	return ""
}

// splitComments splits comments, the ones of issue, whose body is body, into
// the agreements of the triage and the questions and answers: the first
// question of the Implementer with permissions divides them. Only the authors
// with permissions on the repo count: it warns on log about any other comment
// that would have entered and about an Agent Brief of any other author.
func splitComments(ctx context.Context, log *runLog, issue int, body string, comments []Comment) issueComments {
	first := slices.IndexFunc(comments, func(c Comment) bool {
		return c.hasPermissions() && c.isQuestion()
	})
	if first < 0 {
		first = len(comments)
	}
	return issueComments{
		agreements: agreementsOf(ctx, log, issue, body, comments[:first]),
		answers:    quoteAnswers(ctx, log, issue, comments[first:]),
	}
}

// startsWith says whether the body of c starts with marker. A marker counts
// only at the start, where the Driver writes it: a comment may name one.
func (c Comment) startsWith(marker string) bool {
	return strings.HasPrefix(strings.TrimSpace(c.Body), marker)
}

// HasMarker says whether c is a comment marked with marker that counts: its
// body starts with marker, without counting spaces, and its author has
// permissions on the repo. On a public repo anyone can write a marker; a
// comment that does not count is as if it did not exist.
func (c Comment) HasMarker(marker string) bool {
	return c.hasPermissions() && c.startsWith(marker)
}

// isFactory says whether c is a comment of the Driver, whatever its marker.
func (c Comment) isFactory() bool {
	return c.startsWith(factoryMark)
}

// warnLeftOut warns on log that c, a comment of issue, does not enter the
// Brief because its author has no permissions on the repo.
func warnLeftOut(ctx context.Context, log *runLog, issue int, c Comment) {
	log.WarnContext(ctx, fmt.Sprintf("el comentario de @%s en el issue #%d no entra en el Brief: solo entran los de quien tiene permisos en el repo (%s), y quien lo escribió es %s.",
		c.Author, issue, strings.Join(associationsWithPermissions, ", "), c.Association))
}

// hasPermissions says whether the author of c has permissions on the repo.
func (c Comment) hasPermissions() bool {
	return slices.Contains(associationsWithPermissions, c.Association)
}

// quote is text as a Markdown quote, so none of its headings passes for a
// section of the Brief.
func quote(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight("> "+line, " \r")
	}
	return strings.Join(lines, "\n")
}
