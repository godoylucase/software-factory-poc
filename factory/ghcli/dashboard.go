package ghcli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/godoylucase/software-factory-poc/factory/dashboard"
)

var _ dashboard.GitHub = (*Client)(nil)

// openIssuesLimit is how many issues of a label OpenIssuesWithLabel reads:
// more than a repository has open in ready-for-agent or needs-info.
const openIssuesLimit = "1000"

// OpenIssuesWithLabel implements dashboard.GitHub with `gh issue list`.
func (c *Client) OpenIssuesWithLabel(ctx context.Context, label string) ([]int, error) {
	out, err := c.run(ctx, "", "issue", "list", "--repo", c.repo, "--label", label, "--state", "open",
		"--limit", openIssuesLimit, "--json", "number")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Number int `json:"number"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("gh issue list --label %s: salida ilegible: %w", label, err)
	}
	issues := make([]int, 0, len(raw))
	for _, i := range raw {
		issues = append(issues, i.Number)
	}
	return issues, nil
}

// PullRequest implements dashboard.GitHub with `gh pr list`, which lists the
// most recent pull request first. It ignores pull requests from forks.
func (c *Client) PullRequest(ctx context.Context, head, base string) (dashboard.PullRequest, bool, error) {
	out, err := c.run(ctx, "", "pr", "list", "--repo", c.repo, "--head", head, "--base", base, "--state", "all",
		"--limit", headPullRequestsLimit, "--json", "url,state,isDraft,isCrossRepository")
	if err != nil {
		return dashboard.PullRequest{}, false, err
	}
	type rawPR struct {
		URL               string `json:"url"`
		State             string `json:"state"`
		IsDraft           bool   `json:"isDraft"`
		IsCrossRepository bool   `json:"isCrossRepository"`
	}
	var raw []rawPR
	if err := json.Unmarshal(out, &raw); err != nil {
		return dashboard.PullRequest{}, false, fmt.Errorf("gh pr list --head %s: salida ilegible: %w", head, err)
	}
	pr, ok := firstOwn(raw, func(pr rawPR) bool { return pr.IsCrossRepository })
	if !ok {
		return dashboard.PullRequest{}, false, nil
	}
	return dashboard.PullRequest{URL: pr.URL, State: strings.ToLower(pr.State), Draft: pr.IsDraft}, true, nil
}
