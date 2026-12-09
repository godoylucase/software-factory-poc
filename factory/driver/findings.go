package driver

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"
)

// maxCommentLength is the most characters GitHub takes in the body of a
// comment.
const maxCommentLength = 65536

// reviewFinding is a Finding of the Reviewer as the Run Summary records it:
// without its suggestion, which goes only on the pull request.
type reviewFinding struct {
	// Resume is the number of the Resume whose review returned it.
	Resume  int    `json:"resume"`
	Axis    string `json:"axis"`
	File    string `json:"file"`
	Line    *int   `json:"line,omitempty"`
	Summary string `json:"summary"`
}

// findingsMarker is the marker of the comment of the Findings of the review
// of the Resume resume on the pull request.
func findingsMarker(resume int) string {
	return fmt.Sprintf("<!-- factory:review-findings resume=%d -->", resume)
}

// findingsComment is the body of the comment of findings, the Findings of
// the review of the Resume resume: the marker, the state of the whole list
// and the Findings numbered, under the title of their axis.
func findingsComment(resume int, findings []finding, state string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n## Findings del Reviewer\n\nEstado: %s\n", findingsMarker(resume), state)
	n := 0
	for _, axis := range []struct{ name, title string }{{axisStandards, "Standards"}, {axisSpec, "Spec"}} {
		title := false
		for _, f := range findings {
			if f.Axis != axis.name {
				continue
			}
			if !title {
				fmt.Fprintf(&b, "\n### %s\n\n", axis.title)
				title = true
			}
			n++
			where := f.File
			if f.Line != nil {
				where = fmt.Sprintf("%s:%d", f.File, *f.Line)
			}
			fmt.Fprintf(&b, "%d. `%s`: %s\n   Sugerencia: %s\n", n, where, oneLine(f.Summary), oneLine(f.Suggestion))
		}
	}
	return b.String()
}

// publishFindings creates or updates, on pr, the comment of findings of the
// review of this Resume, with state. Publishing them is never a Gate: if it
// cannot, it warns in the Run Summary, and the Run goes on.
func (r *run) publishFindings(ctx context.Context, pr PullRequest, findings []finding, state string) {
	body := findingsComment(r.resume, findings, state)
	var err error
	if n := utf8.RuneCountInString(body); n > maxCommentLength {
		// Too long a comment is not cut nor split: it is one more failure.
		err = fmt.Errorf("el comentario tiene %d caracteres y GitHub acepta hasta %d", n, maxCommentLength)
	} else {
		err = r.github.UpsertComment(ctx, pr.Number, findingsMarker(r.resume), body)
	}
	if err != nil {
		warning := fmt.Sprintf("no se pudieron publicar los Findings del Resume %d en el PR %s (%v); el Run sigue", r.resume, pr.URL, err)
		r.measure(func(s *runSummary) { s.Warnings = append(s.Warnings, warning) })
	}
}
