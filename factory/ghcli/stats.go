package ghcli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/stats"
)

var _ stats.GitHub = (*Client)(nil)

// CommentsWithMarker implements stats.GitHub by listing every comment of the
// issues of the repository with the API, a hundred per page. It leaves out
// the comments that do not count, as driver.Comment.HasMarker says.
func (c *Client) CommentsWithMarker(ctx context.Context, marker string) ([]stats.Comment, error) {
	out, err := c.run(ctx, "", "api", "--paginate", fmt.Sprintf("repos/%s/issues/comments?per_page=100", c.repo),
		"--jq", ".[] | {id, issue_url, body, updated_at, association: .author_association}")
	if err != nil {
		return nil, err
	}
	var comments []stats.Comment
	scanner := bufio.NewScanner(bytes.NewReader(out))
	scanner.Buffer(nil, 16<<20)
	for scanner.Scan() {
		if len(bytes.TrimSpace(scanner.Bytes())) == 0 {
			continue
		}
		var raw struct {
			ID          int64  `json:"id"`
			IssueURL    string `json:"issue_url"`
			Body        string `json:"body"`
			UpdatedAt   string `json:"updated_at"`
			Association string `json:"association"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &raw); err != nil {
			return nil, fmt.Errorf("gh api comments del repo: salida ilegible: %w", err)
		}
		if !(driver.Comment{Association: raw.Association, Body: raw.Body}).HasMarker(marker) {
			continue
		}
		number, err := strconv.Atoi(raw.IssueURL[strings.LastIndex(raw.IssueURL, "/")+1:])
		if err != nil {
			return nil, fmt.Errorf("gh api comments del repo: salida ilegible: el issue de %q no es un número", raw.IssueURL)
		}
		comments = append(comments, stats.Comment{ID: raw.ID, Issue: number, Body: raw.Body, UpdatedAt: raw.UpdatedAt})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("gh api comments del repo: %w", err)
	}
	return comments, nil
}

// PullRequestCommits implements stats.GitHub by listing the commits of the
// pull request with the API, a hundred per page.
func (c *Client) PullRequestCommits(ctx context.Context, number int) ([]stats.Commit, error) {
	out, err := c.run(ctx, "", "api", "--paginate", fmt.Sprintf("repos/%s/pulls/%d/commits?per_page=100", c.repo, number),
		"--jq", ".[] | {sha, parents: [.parents[].sha], message: .commit.message}")
	if err != nil {
		return nil, err
	}
	var commits []stats.Commit
	scanner := bufio.NewScanner(bytes.NewReader(out))
	scanner.Buffer(nil, 16<<20)
	for scanner.Scan() {
		if len(bytes.TrimSpace(scanner.Bytes())) == 0 {
			continue
		}
		var raw struct {
			SHA     string   `json:"sha"`
			Parents []string `json:"parents"`
			Message string   `json:"message"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &raw); err != nil {
			return nil, fmt.Errorf("gh api commits del PR #%d: salida ilegible: %w", number, err)
		}
		commits = append(commits, stats.Commit{SHA: raw.SHA, Parents: raw.Parents, Message: raw.Message})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("gh api commits del PR #%d: %w", number, err)
	}
	return commits, nil
}

// LastPullRequest implements stats.GitHub with `gh pr list`, which lists the
// most recent pull request first. It ignores pull requests from forks.
func (c *Client) LastPullRequest(ctx context.Context, branch string) (stats.PullRequest, bool, error) {
	out, err := c.run(ctx, "", "pr", "list", "--repo", c.repo, "--head", branch, "--state", "all",
		"--limit", headPullRequestsLimit, "--json", "number,state,isCrossRepository")
	if err != nil {
		return stats.PullRequest{}, false, err
	}
	type rawPR struct {
		Number            int    `json:"number"`
		State             string `json:"state"`
		IsCrossRepository bool   `json:"isCrossRepository"`
	}
	var raw []rawPR
	if err := json.Unmarshal(out, &raw); err != nil {
		return stats.PullRequest{}, false, fmt.Errorf("gh pr list --head %s: salida ilegible: %w", branch, err)
	}
	pr, ok := firstOwn(raw, func(pr rawPR) bool { return pr.IsCrossRepository })
	if !ok {
		return stats.PullRequest{}, false, nil
	}
	return stats.PullRequest{Number: pr.Number, State: strings.ToLower(pr.State)}, true, nil
}
