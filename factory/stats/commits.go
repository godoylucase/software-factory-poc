package stats

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// kindOwnCommit is the kind of the Intervention of a commit on the branch of
// the PR without the trailer Factory-Run.
const kindOwnCommit = "commit propio"

// ownCommits are the Interventions of the commits of the PR number of the Run
// of issue: one per commit without the trailer Factory-Run, except a merge of
// the base without conflicts. A merge of the base is a merge whose second
// parent is not a commit of the PR, so it is on the base: commits are the
// ones of the PR that are not on its base. A merge that cannot be redone in
// the checkout dir counts, marked unverified, with a warning.
func ownCommits(ctx context.Context, dir string, issue, number int, commits []Commit) ([]intervention, []string) {
	var (
		out      []intervention
		warnings []string
		fetched  bool
	)
	ofPR := map[string]bool{}
	for _, c := range commits {
		ofPR[c.SHA] = true
	}
	for _, c := range commits {
		if hasRunTrailer(c.Message) {
			continue
		}
		what := kindOwnCommit + " " + short(c.SHA)
		if len(c.Parents) == 2 && !ofPR[c.Parents[1]] {
			if !fetched {
				fetchPullRequest(ctx, dir, number)
				fetched = true
			}
			clean, err := cleanMerge(ctx, dir, c)
			if err != nil {
				what += " (sin verificar)"
				warnings = append(warnings, fmt.Sprintf("- #%d: el merge %s de su PR #%d queda sin verificar (%v)\n",
					issue, short(c.SHA), number, err))
			} else if clean {
				continue
			}
		}
		out = append(out, intervention{what: what, kind: kindOwnCommit})
	}
	return out, warnings
}

// hasRunTrailer says message has the trailer Factory-Run: in its last
// paragraph, which is not the subject.
func hasRunTrailer(message string) bool {
	paragraphs := strings.Split(strings.TrimSpace(strings.ReplaceAll(message, "\r\n", "\n")), "\n\n")
	if len(paragraphs) < 2 {
		return false
	}
	for line := range strings.SplitSeq(paragraphs[len(paragraphs)-1], "\n") {
		if strings.HasPrefix(line, driver.TrailerRun+":") {
			return true
		}
	}
	return false
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// fetchPullRequest brings to the checkout dir the commits of the PR number
// from refs/pull/<number>/head of origin, because the branch may be deleted.
// It writes no ref, not even FETCH_HEAD. It is best effort: a merge whose
// commits git still does not have is left unverified.
func fetchPullRequest(ctx context.Context, dir string, number int) {
	_, _ = gitOutput(ctx, dir, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head",
		"origin", fmt.Sprintf("refs/pull/%d/head", number))
}

// cleanMerge says the merge c is the merge of its two parents without
// conflicts: git merge-tree redoes it with the same tree as c. An error says
// it could not be redone.
func cleanMerge(ctx context.Context, dir string, c Commit) (bool, error) {
	tree, err := gitOutput(ctx, dir, "rev-parse", "--verify", c.SHA+"^{tree}")
	if err != nil {
		return false, err
	}
	redone, err := gitOutput(ctx, dir, "merge-tree", "--write-tree", c.Parents[0], c.Parents[1])
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		// git merge-tree exits with 1 when the merge has conflicts.
		return false, nil
	}
	if err != nil {
		return false, err
	}
	first, _, _ := strings.Cut(redone, "\n")
	return first == tree, nil
}

// gitOutput runs git in dir and returns its trimmed standard output. Its
// error carries the standard error of git, in one line.
func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // the measurement chooses the git arguments
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.Join(strings.Fields(stderr.String()), " "))
	}
	return strings.TrimSpace(string(out)), nil
}
