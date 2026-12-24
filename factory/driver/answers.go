package driver

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// questionMarker is the marker of the comment with the open questions of the
// Implementer: from the first one on, the comments of an issue are its
// questions and answers.
const questionMarker = "<!-- factory:open-question -->"

// factoryMark starts every comment of the Driver on an issue, whatever its
// marker.
const factoryMark = "<!-- factory:"

// agentBriefHeading matches the heading of an Agent Brief, the one the
// triage leaves: a whole line, of any level and in any case.
var agentBriefHeading = regexp.MustCompile(`(?mi)^#{1,6}[ \t]+Agent Brief[ \t]*$`)

// agreementsIntro opens the section of the agreements of the triage of a
// Brief.
const agreementsIntro = "Lo acordado en el triage, en los comentarios de cada issue: el último con el encabezado «Agent Brief» " +
	"y los que le siguen hasta la primera pregunta del **Implementer**, en orden y separado por issue. " +
	"Completa el spec y, si hay una contradicción, prevalece lo más nuevo: lo acordado en el triage sobre el cuerpo del issue, " +
	"un comentario posterior sobre uno anterior y una respuesta de «Preguntas y respuestas» sobre lo acordado en el triage."

// answersIntro opens the section of the questions and answers of a Brief.
const answersIntro = "Lo que preguntó el **Implementer** y lo que contestó el HumanEngineer, en orden y separado por issue. " +
	"Una respuesta completa el spec y, si hay una contradicción con el cuerpo del issue, prevalece la respuesta."

// associationsWithPermissions are the associations of the authors whose
// comments enter a Brief.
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

// agreementsText is the text of the agreements of the triage as their authors
// wrote it, for the checks of the preflight.
func (ic issueComments) agreementsText() string {
	bodies := make([]string, len(ic.agreements))
	for i, c := range ic.agreements {
		bodies[i] = c.Body
	}
	return strings.Join(bodies, "\n\n")
}

// quotedAgreements are the agreements of the triage, as a Brief quotes them;
// empty without agreements.
func (ic issueComments) quotedAgreements() string {
	quotes := make([]string, len(ic.agreements))
	for i, c := range ic.agreements {
		quotes[i] = fmt.Sprintf("Comentario de @%s:\n\n%s", c.Author, quote(c.Body))
	}
	return strings.Join(quotes, "\n\n")
}

// commentsCache keeps what the Briefs take from the comments of each issue as
// this start read them, so the preflight and every Role work on the same spec
// and a comment left out is warned about once. The tickets of a Breakdown read
// it in parallel.
type commentsCache struct {
	mu      sync.Mutex
	byIssue map[int]issueComments
}

// read returns what the Briefs take from the comments of issue, whose body is
// body. It reads them from gh once per start, and warns on log about the
// comments it leaves out.
func (c *commentsCache) read(ctx context.Context, gh GitHub, log *runLog, issue int, body string) (issueComments, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ic, ok := c.byIssue[issue]; ok {
		return ic, nil
	}
	comments, err := gh.Comments(ctx, issue)
	if err != nil {
		return issueComments{}, err
	}
	if c.byIssue == nil {
		c.byIssue = map[int]issueComments{}
	}
	ic := splitComments(ctx, log, issue, body, comments)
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
		ic, err := r.comments.read(ctx, r.github, r.log, n, r.issueBody(n))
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
// the agreements of the triage and the questions and answers. Only the
// authors with permissions on the repo count: it warns on log about any other
// comment that would have entered and about an Agent Brief of any other
// author.
func splitComments(ctx context.Context, log *runLog, issue int, body string, comments []Comment) issueComments {
	first := slices.IndexFunc(comments, func(c Comment) bool {
		return c.hasPermissions() && strings.HasPrefix(strings.TrimSpace(c.Body), questionMarker)
	})
	if first < 0 {
		first = len(comments)
	}
	triage := comments[:first]
	start := -1
	for i, c := range triage {
		if c.hasPermissions() && c.isAgentBrief() {
			start = i
		}
	}
	var agreements []Comment
	for i, c := range triage {
		switch {
		case !c.hasPermissions() && ((start >= 0 && i > start) || c.isAgentBrief()):
			warnLeftOut(ctx, log, issue, c)
		case i < start, start < 0, strings.HasPrefix(strings.TrimSpace(c.Body), factoryMark):
			// Before the Agent Brief, or a comment of the Driver.
		case i == start && agentBriefHeading.MatchString(body):
			// The body already has the Agent Brief.
		default:
			agreements = append(agreements, Comment{Author: c.Author, Association: c.Association, Body: strings.TrimSpace(c.Body)})
		}
	}
	return issueComments{agreements: agreements, answers: quoteAnswers(ctx, log, issue, comments[first:])}
}

// isAgentBrief says whether c is an Agent Brief: a comment with its heading
// that is not of the Driver.
func (c Comment) isAgentBrief() bool {
	body := strings.TrimSpace(c.Body)
	return !strings.HasPrefix(body, factoryMark) && agentBriefHeading.MatchString(body)
}

// quoteAnswers quotes, in order, the questions and answers among comments, the
// ones of issue: from the first question on, every question and every comment
// without a marker of the factory. Only the authors with permissions on the
// repo count: it warns on log about any other comment after the first
// question.
func quoteAnswers(ctx context.Context, log *runLog, issue int, comments []Comment) string {
	var quotes []string
	for _, c := range comments {
		// A marker counts only at the start, where the Driver writes it: an
		// answer may name one.
		body, question := strings.CutPrefix(strings.TrimSpace(c.Body), questionMarker)
		trusted := c.hasPermissions()
		started := len(quotes) > 0 || (question && trusted)
		if !started {
			continue
		}
		if !trusted {
			warnLeftOut(ctx, log, issue, c)
			continue
		}
		if strings.HasPrefix(body, factoryMark) {
			continue
		}
		title := fmt.Sprintf("Respuesta de @%s:", c.Author)
		if question {
			title = "Pregunta del **Implementer**:"
		}
		quotes = append(quotes, title+"\n\n"+quote(body))
	}
	return strings.Join(quotes, "\n\n")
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
