package driver

import (
	"context"
	"fmt"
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

// answersIntro opens the section of the questions and answers of a Brief.
const answersIntro = "Lo que preguntó el **Implementer** y lo que contestó el HumanEngineer, en orden y separado por issue. " +
	"Una respuesta completa el spec y, si hay una contradicción con el cuerpo del issue, prevalece la respuesta."

// associationsWithPermissions are the associations of the authors whose
// comments enter a Brief.
var associationsWithPermissions = []string{AssociationOwner, AssociationMember, AssociationCollaborator}

// answersCache keeps the questions and answers of each issue as this start
// read them, so every Role works on the same spec and a comment left out is
// warned about once. The tickets of a Breakdown read it in parallel.
type answersCache struct {
	mu      sync.Mutex
	byIssue map[int]string
}

// roundAnswers is the section of the questions and answers of the Briefs of
// round; empty if there are none. The round of a ticket gets its own and the
// ones of the issue of the Run; any other, the ones of the issue and of every
// ticket.
func (r *run) roundAnswers(ctx context.Context, round attemptRound) (string, error) {
	var issues []int
	switch {
	case round.ticket != nil:
		issues = []int{round.ticket.Number, r.issue.Number}
	case r.breakdown != nil:
		issues = slices.Concat([]int{r.issue.Number}, r.ticketNumbers())
	default:
		issues = []int{r.issue.Number}
	}
	parts := []string{answersIntro}
	for _, n := range issues {
		answers, err := r.issueAnswers(ctx, n)
		if err != nil {
			return "", stageStopErr(round.stage,
				fmt.Sprintf("no se pudieron leer los comentarios del issue #%d, de donde salen las preguntas y respuestas del Brief: %v", n, err),
				fmt.Sprintf("volvé a correr `make factory ISSUE=%d` para retomar el Run", r.issue.Number))
		}
		if answers != "" {
			parts = append(parts, fmt.Sprintf("### Issue #%d", n), answers)
		}
	}
	if len(parts) == 1 {
		return "", nil
	}
	return strings.Join(parts, "\n\n"), nil
}

// issueAnswers returns the questions and answers of issue, as a Brief quotes
// them; empty without questions. It reads them from GitHub once per start.
func (r *run) issueAnswers(ctx context.Context, issue int) (string, error) {
	r.answers.mu.Lock()
	defer r.answers.mu.Unlock()
	if answers, ok := r.answers.byIssue[issue]; ok {
		return answers, nil
	}
	comments, err := r.github.Comments(ctx, issue)
	if err != nil {
		return "", err
	}
	if r.answers.byIssue == nil {
		r.answers.byIssue = map[int]string{}
	}
	answers := r.quoteAnswers(ctx, issue, comments)
	r.answers.byIssue[issue] = answers
	return answers, nil
}

// quoteAnswers quotes, in order, the questions and answers among comments, the
// ones of issue: from the first question on, every question and every comment
// without a marker of the factory. Only the authors with permissions on the
// repo count: it warns on the log about any other comment after the first
// question.
func (r *run) quoteAnswers(ctx context.Context, issue int, comments []Comment) string {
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
			r.log.WarnContext(ctx, fmt.Sprintf("el comentario de @%s en el issue #%d no entra en el Brief: solo entran los de quien tiene permisos en el repo (%s), y quien lo escribió es %s.",
				c.Author, issue, strings.Join(associationsWithPermissions, ", "), c.Association))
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
