package driver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// maxCommentLength is the most characters GitHub takes in the body of a
// comment.
const maxCommentLength = 65536

// The ends of the hidden block of the comment of the Findings, an HTML
// comment with their JSON.
const (
	findingsDataOpen  = "<!-- factory:review-findings-data\n"
	findingsDataClose = "\n-->\n"
)

// findingsMarker is the marker of the comment of the Findings of the review
// of the Resume resume on the pull request.
func findingsMarker(resume int) string {
	return fmt.Sprintf("<!-- factory:review-findings resume=%d -->", resume)
}

// publishedReview is what the hidden block of the comment of the Findings
// keeps: the commit the Reviewer reviewed and its Findings, whole, so that a
// Resume can correct them without reviewing again.
type publishedReview struct {
	Commit   string    `json:"commit"`
	Findings []finding `json:"findings"`
}

// findingsComment is the body of the comment of the Findings of review, the
// review of the Resume resume: the marker, the hidden block with review, the
// state of the whole list and the Findings numbered, under the title of their
// axis, each one with what was done with it if outcomes, by its number in the
// Brief of the correction, has it.
func findingsComment(resume int, review publishedReview, state string, outcomes map[int]findingOutcome) (string, error) {
	// json.Marshal escapes <, > and &, so no text of a Finding can close the
	// HTML comment of the block.
	data, err := json.Marshal(review)
	if err != nil {
		return "", fmt.Errorf("no se pudieron codificar los Findings: %w", err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n%s%s%s## Findings del Reviewer\n\nEstado: %s\n",
		findingsMarker(resume), findingsDataOpen, data, findingsDataClose, state)
	n := 0
	for _, axis := range []struct{ name, title string }{{axisStandards, "Standards"}, {axisSpec, "Spec"}} {
		title := false
		for i, f := range review.Findings {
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
			// The Brief of the correction numbers the Findings in their order,
			// not by axis.
			if o, ok := outcomes[i+1]; ok {
				fmt.Fprintf(&b, "   Qué se hizo: %s\n", o.text())
			}
		}
	}
	return b.String(), nil
}

// parseFindingsComment reads the hidden block of body, a comment of the
// Findings. It reports false if the block is missing or unreadable, or has
// no commit or no Findings.
func parseFindingsComment(body string) (publishedReview, bool) {
	_, rest, ok := strings.Cut(body, findingsDataOpen)
	if !ok {
		return publishedReview{}, false
	}
	data, _, ok := strings.Cut(rest, findingsDataClose)
	if !ok {
		return publishedReview{}, false
	}
	var review publishedReview
	if err := json.Unmarshal([]byte(data), &review); err != nil {
		return publishedReview{}, false
	}
	if review.Commit == "" || len(review.Findings) == 0 {
		return publishedReview{}, false
	}
	return review, true
}

// publishFindings creates or updates, on pr, the comment of the Findings of
// review, the review of the Resume resume, with state and outcomes, what was
// done with each Finding (nil before the correction ends). Publishing them is
// never a Gate: if it cannot, it warns in the Run Summary, and the Run goes
// on.
func (r *run) publishFindings(ctx context.Context, pr PullRequest, resume int, review publishedReview, state string, outcomes map[int]findingOutcome) {
	body, err := findingsComment(resume, review, state, outcomes)
	if err == nil {
		if n := utf8.RuneCountInString(body); n > maxCommentLength {
			// Too long a comment is not cut nor split: it is one more failure.
			err = fmt.Errorf("el comentario tiene %d caracteres y GitHub acepta hasta %d", n, maxCommentLength)
		} else {
			err = r.github.UpsertComment(ctx, pr.Number, findingsMarker(resume), body)
		}
	}
	if err != nil {
		r.summary.warn(fmt.Sprintf("no se pudieron publicar los Findings del Resume %d en el PR %s (%v); el Run sigue", resume, pr.URL, err))
	}
}

// publishedFindings reads, on pr, the comment of the Findings of the most
// recent Resume before this one that published one, and returns its review
// and its Resume if the Reviewer reviewed head: a review the Run did not end,
// whose Findings a Resume corrects without invoking the Reviewer. Reading
// them is never a Gate: if it cannot, it warns in the Run Summary and reports
// false, and the Reviewer runs.
func (r *run) publishedFindings(ctx context.Context, pr PullRequest, head string) (publishedReview, int, bool) {
	for resume := r.resume - 1; resume >= 0; resume-- {
		body, found, err := r.github.FindComment(ctx, pr.Number, findingsMarker(resume))
		if err != nil {
			r.summary.warn(fmt.Sprintf("no se pudieron leer los Findings publicados en el PR %s (%v); el Reviewer corre", pr.URL, err))
			return publishedReview{}, 0, false
		}
		if !found {
			continue
		}
		review, ok := parseFindingsComment(body)
		if !ok || review.Commit != head {
			return publishedReview{}, 0, false
		}
		return review, resume, true
	}
	return publishedReview{}, 0, false
}
