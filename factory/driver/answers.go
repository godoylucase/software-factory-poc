package driver

import (
	"context"
	"fmt"
	"strings"
)

// questionMarker is the marker of the comment with the open questions of the
// Implementer: from the first one on, the comments of an issue are its
// questions and answers.
const questionMarker = "<!-- factory:open-question -->"

// answersIntro opens the section of the questions and answers of a Brief.
const answersIntro = "Lo que preguntó el **Implementer** y lo que contestó el HumanEngineer, en orden y separado por issue. " +
	"Una respuesta completa el spec y, si hay una contradicción con el cuerpo del issue, prevalece la respuesta."

// isQuestion says whether c is a comment with open questions of the
// Implementer.
func (c Comment) isQuestion() bool {
	return c.startsWith(questionMarker)
}

// quoteAnswers quotes, in order, the questions and answers among comments, the
// ones of issue from its first question on: every question and every comment
// without a marker of the factory. Only the authors with permissions on the
// repo count: it warns on log about any other comment.
func quoteAnswers(ctx context.Context, log *runLog, issue int, comments []Comment) string {
	var quotes []string
	for _, c := range comments {
		switch {
		case !c.hasPermissions():
			warnLeftOut(ctx, log, issue, c)
		case c.isQuestion():
			body := strings.TrimPrefix(strings.TrimSpace(c.Body), questionMarker)
			quotes = append(quotes, "Pregunta del **Implementer**:\n\n"+quote(body))
		case c.isFactory():
			// A comment of the Driver.
		default:
			quotes = append(quotes, fmt.Sprintf("Respuesta de @%s:\n\n%s", c.Author, quote(c.Body)))
		}
	}
	return strings.Join(quotes, "\n\n")
}
