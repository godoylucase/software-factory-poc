package driver

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// agentBriefHeading matches the heading of an Agent Brief, the one the
// triage leaves: a whole line, of any level and in any case. The line may end
// with CRLF, as GitHub keeps what is written on its web.
var agentBriefHeading = regexp.MustCompile(`(?mi)^#{1,6}[ \t]+Agent Brief[ \t\r]*$`)

// agreementsIntro opens the section of the agreements of the triage of a
// Brief.
const agreementsIntro = "Lo acordado en el triage, en los comentarios de cada issue: el último con el encabezado «Agent Brief» " +
	"y los que le siguen hasta la primera pregunta del **Implementer**, en orden y separado por issue. " +
	"Completa el spec y, si hay una contradicción, prevalece lo más nuevo: lo acordado en el triage sobre el cuerpo del issue, " +
	"un comentario posterior sobre uno anterior y una respuesta de «Preguntas y respuestas» sobre lo acordado en el triage."

// agreementsOf returns the agreements of the triage among triage, the
// comments of issue before its first question, whose body is body: the last
// Agent Brief of an author with permissions and the comments that follow it,
// without the ones of the Driver. An Agent Brief already in body is not
// repeated. It warns on log about a comment of an author without permissions
// that would have entered and about any Agent Brief of such an author.
func agreementsOf(ctx context.Context, log *runLog, issue int, body string, triage []Comment) []Comment {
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
		case i < start, start < 0, c.isFactory():
			// Before the Agent Brief, or a comment of the Driver.
		case i == start && agentBriefHeading.MatchString(body):
			// The body already has the Agent Brief.
		default:
			agreements = append(agreements, Comment{Author: c.Author, Association: c.Association, Body: strings.TrimSpace(c.Body)})
		}
	}
	return agreements
}

// isAgentBrief says whether c is an Agent Brief: a comment with its heading
// that is not of the Driver.
func (c Comment) isAgentBrief() bool {
	return !c.isFactory() && agentBriefHeading.MatchString(c.Body)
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
