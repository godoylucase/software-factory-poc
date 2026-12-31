// Package ghcli is the real GitHub of the Driver, of the Dashboard and of the
// measurement of make factory-stats: an adapter of driver.GitHub,
// dashboard.GitHub and stats.GitHub that runs the gh executable.
package ghcli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

var _ driver.GitHub = (*Client)(nil)

// notFound is how gh says that an issue or a pull request does not exist.
const notFound = "Could not resolve to an issue or pull request"

// Client is a driver.GitHub that runs gh against one repository.
type Client struct {
	executable string
	repo       string
}

// New returns a Client that runs the gh at cfg.Executable (looked up in PATH
// if it has no slash) against cfg.Repo.
func New(cfg driver.GitHubConfig) *Client {
	return &Client{executable: cfg.Executable, repo: cfg.Repo}
}

// CheckAuth implements driver.GitHub with `gh auth status`.
func (c *Client) CheckAuth(ctx context.Context) error {
	_, err := c.run(ctx, "", "auth", "status")
	return err
}

// issueQuery reads an issue with its labels, its state and the issues that
// block it, with their state and their repo: a blocker may be of another
// repo, and its number alone would name an issue of this one. It asks for an
// issue or a pull request so gh answers a number that does not exist with
// notFound.
const issueQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    issueOrPullRequest(number: $number) {
      ... on Issue {
        number
        title
        body
        state
        labels(first: 100) { nodes { name } }
        blockedBy(first: 100) { nodes { number state repository { nameWithOwner } } }
      }
    }
  }
}`

// Issue implements driver.GitHub with the GraphQL API, which reads the
// issues that block it and their state in the same query.
func (c *Client) Issue(ctx context.Context, number int) (driver.Issue, error) {
	owner, name := c.ownerAndName()
	out, err := c.run(ctx, "", "api", "graphql",
		"-F", "owner="+owner, "-F", "name="+name, "-F", "number="+strconv.Itoa(number),
		"-f", "query="+issueQuery, "--jq", ".data.repository.issueOrPullRequest")
	if err != nil {
		return driver.Issue{}, err
	}
	var raw struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Body   string `json:"body"`
		State  string `json:"state"`
		Labels struct {
			Nodes []struct {
				Name string `json:"name"`
			} `json:"nodes"`
		} `json:"labels"`
		BlockedBy struct {
			Nodes []struct {
				Number     int    `json:"number"`
				State      string `json:"state"`
				Repository struct {
					NameWithOwner string `json:"nameWithOwner"`
				} `json:"repository"`
			} `json:"nodes"`
		} `json:"blockedBy"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return driver.Issue{}, fmt.Errorf("gh api graphql issue #%d: salida ilegible: %w", number, err)
	}
	if raw.Number == 0 {
		return driver.Issue{}, fmt.Errorf("gh api graphql issue #%d: %w: es un pull request, no un issue", number, driver.ErrNotFound)
	}
	issue := driver.Issue{Number: raw.Number, Title: raw.Title, Body: raw.Body, State: strings.ToLower(raw.State)}
	for _, l := range raw.Labels.Nodes {
		issue.Labels = append(issue.Labels, l.Name)
	}
	for _, b := range raw.BlockedBy.Nodes {
		issue.BlockedBy = append(issue.BlockedBy, driver.Blocker{
			Repo: b.Repository.NameWithOwner, Number: b.Number, State: strings.ToLower(b.State),
		})
	}
	return issue, nil
}

// subIssuesQuery reads one page of the sub-issues of an issue with their
// labels, state and the issues that block them.
const subIssuesQuery = `query($owner: String!, $name: String!, $number: Int!, $endCursor: String) {
  repository(owner: $owner, name: $name) {
    issue(number: $number) {
      subIssues(first: 50, after: $endCursor) {
        nodes {
          number
          body
          state
          labels(first: 100) { nodes { name } }
          blockedBy(first: 100) { nodes { number } }
        }
        pageInfo { hasNextPage endCursor }
      }
    }
  }
}`

// subIssuesJQ turns every page of subIssuesQuery into one JSON line per
// sub-issue.
const subIssuesJQ = `.data.repository.issue.subIssues.nodes[] | ` +
	`{number, body, state, labels: [.labels.nodes[].name], blocked_by: [.blockedBy.nodes[].number]}`

// SubIssues implements driver.GitHub with the GraphQL API, which reads the
// dependencies of every sub-issue in the same query.
func (c *Client) SubIssues(ctx context.Context, issue int) ([]driver.SubIssue, error) {
	owner, name := c.ownerAndName()
	out, err := c.run(ctx, "", "api", "graphql", "--paginate",
		"-F", "owner="+owner, "-F", "name="+name, "-F", "number="+strconv.Itoa(issue),
		"-f", "query="+subIssuesQuery, "--jq", subIssuesJQ)
	if err != nil {
		return nil, err
	}
	var subs []driver.SubIssue
	scanner := bufio.NewScanner(bytes.NewReader(out))
	scanner.Buffer(nil, 16<<20)
	for scanner.Scan() {
		if len(bytes.TrimSpace(scanner.Bytes())) == 0 {
			continue
		}
		var raw struct {
			Number    int      `json:"number"`
			Body      string   `json:"body"`
			State     string   `json:"state"`
			Labels    []string `json:"labels"`
			BlockedBy []int    `json:"blocked_by"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &raw); err != nil {
			return nil, fmt.Errorf("gh api graphql sub-issues de #%d: salida ilegible: %w", issue, err)
		}
		subs = append(subs, driver.SubIssue{
			Number:    raw.Number,
			Body:      raw.Body,
			Labels:    raw.Labels,
			State:     strings.ToLower(raw.State),
			BlockedBy: raw.BlockedBy,
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("gh api graphql sub-issues de #%d: %w", issue, err)
	}
	return subs, nil
}

// createSubIssueIDsQuery reads the node ids of the repository and the parent
// issue that createIssue needs.
const createSubIssueIDsQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    id
    issue(number: $number) { id }
  }
}`

// labelIDQuery reads the node id of a label by its name, so it finds the
// label whatever the number of labels of the repository.
const labelIDQuery = `query($owner: String!, $name: String!, $label: String!) {
  repository(owner: $owner, name: $name) {
    label(name: $label) { id }
  }
}`

// createSubIssueMutation creates an issue already linked to its parent, so a
// cut never leaves an issue that is not a sub-issue.
const createSubIssueMutation = `mutation($repo: ID!, $parent: ID!, $title: String!, $body: String!, $labels: [ID!]) {
  createIssue(input: {repositoryId: $repo, parentIssueId: $parent, title: $title, body: $body, labelIds: $labels}) {
    issue { number }
  }
}`

// CreateSubIssue implements driver.GitHub with the GraphQL API: it reads the
// node ids of the repository, the parent and every label by its name, then
// creates the issue with its parent and its labels in a single mutation.
func (c *Client) CreateSubIssue(ctx context.Context, parent int, issue driver.NewIssue) (int, error) {
	owner, name := c.ownerAndName()
	out, err := c.run(ctx, "", "api", "graphql",
		"-F", "owner="+owner, "-F", "name="+name, "-F", "number="+strconv.Itoa(parent),
		"-f", "query="+createSubIssueIDsQuery, "--jq", ".data.repository")
	if err != nil {
		return 0, err
	}
	var ids struct {
		ID    string `json:"id"`
		Issue struct {
			ID string `json:"id"`
		} `json:"issue"`
	}
	if err := json.Unmarshal(out, &ids); err != nil {
		return 0, fmt.Errorf("gh api graphql ids de #%d: salida ilegible: %w", parent, err)
	}
	labelIDs := make([]string, 0, len(issue.Labels))
	for _, l := range issue.Labels {
		id, err := c.labelID(ctx, l)
		if err != nil {
			return 0, err
		}
		labelIDs = append(labelIDs, id)
	}

	payload, err := json.Marshal(map[string]any{
		"query": createSubIssueMutation,
		"variables": map[string]any{
			"repo": ids.ID, "parent": ids.Issue.ID, "title": issue.Title, "body": issue.Body, "labels": labelIDs,
		},
	})
	if err != nil {
		return 0, fmt.Errorf("sub-issue de #%d: %w", parent, err)
	}
	out, err = c.run(ctx, string(payload), "api", "graphql", "--input", "-", "--jq", ".data.createIssue.issue.number")
	if err != nil {
		return 0, err
	}
	number, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, fmt.Errorf("gh api graphql createIssue: número ilegible %q", strings.TrimSpace(string(out)))
	}
	return number, nil
}

// labelID returns the node id of the label of the repository named label.
func (c *Client) labelID(ctx context.Context, label string) (string, error) {
	id, ok, err := c.findLabel(ctx, label)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("el repo %s no tiene la etiqueta %q", c.repo, label)
	}
	return id, nil
}

// HasLabel implements driver.GitHub with the GraphQL API, which finds the
// label by its name instead of listing a page of labels.
func (c *Client) HasLabel(ctx context.Context, label string) (bool, error) {
	_, ok, err := c.findLabel(ctx, label)
	return ok, err
}

// findLabel returns the node id of the label of the repository named label,
// and whether there is one.
func (c *Client) findLabel(ctx context.Context, label string) (string, bool, error) {
	owner, name := c.ownerAndName()
	out, err := c.run(ctx, "", "api", "graphql",
		"-F", "owner="+owner, "-F", "name="+name, "-f", "label="+label,
		"-f", "query="+labelIDQuery, "--jq", ".data.repository.label.id")
	if err != nil {
		return "", false, err
	}
	id := strings.TrimSpace(string(out))
	if id == "" || id == "null" {
		return "", false, nil
	}
	return id, true, nil
}

// AddDependency implements driver.GitHub with the dependencies endpoint of
// the API, which takes the id of the blocker, not its number.
func (c *Client) AddDependency(ctx context.Context, issue, blocker int) error {
	out, err := c.run(ctx, "", "api", fmt.Sprintf("repos/%s/issues/%d", c.repo, blocker), "--jq", ".id")
	if err != nil {
		return err
	}
	id, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return fmt.Errorf("gh api del issue #%d: id ilegible %q", blocker, strings.TrimSpace(string(out)))
	}
	payload, err := json.Marshal(map[string]int64{"issue_id": id})
	if err != nil {
		return fmt.Errorf("dependencia de #%d: %w", issue, err)
	}
	_, err = c.run(ctx, string(payload), "api", "--method", "POST", c.issuePath(issue, "dependencies/blocked_by"), "--input", "-")
	return err
}

func (c *Client) ownerAndName() (string, string) {
	owner, name, _ := strings.Cut(c.repo, "/")
	return owner, name
}

// Comment implements driver.GitHub with `gh issue comment`.
func (c *Client) Comment(ctx context.Context, issue int, body string) error {
	_, err := c.run(ctx, body, "issue", "comment", strconv.Itoa(issue), "--repo", c.repo, "--body-file", "-")
	return err
}

// EditLabels implements driver.GitHub with `gh issue edit`. It runs nothing
// if there is nothing to change.
func (c *Client) EditLabels(ctx context.Context, issue int, add, remove []string) error {
	if len(add) == 0 && len(remove) == 0 {
		return nil
	}
	args := []string{"issue", "edit", strconv.Itoa(issue), "--repo", c.repo}
	for _, l := range add {
		args = append(args, "--add-label", l)
	}
	for _, l := range remove {
		args = append(args, "--remove-label", l)
	}
	_, err := c.run(ctx, "", args...)
	return err
}

// comment is a comment as commentsJQ prints it.
type comment struct {
	ID          int64  `json:"id"`
	Body        string `json:"body"`
	Author      string `json:"author"`
	Association string `json:"association"`
}

// commentsJQ turns every page of the comments of an issue into one JSON line
// per comment.
const commentsJQ = ".[] | {id, body, author: .user.login, association: .author_association}"

// Comments implements driver.GitHub by listing the comments of the issue,
// every page of them.
func (c *Client) Comments(ctx context.Context, issue int) ([]driver.Comment, error) {
	listed, err := c.listComments(ctx, issue)
	if err != nil {
		return nil, err
	}
	out := make([]driver.Comment, 0, len(listed))
	for _, cm := range listed {
		out = append(out, cm.driverComment())
	}
	return out, nil
}

// driverComment is cm as the Driver reads it.
func (cm comment) driverComment() driver.Comment {
	return driver.Comment{Author: cm.Author, Association: cm.Association, Body: cm.Body}
}

// FindComment implements driver.GitHub by listing the comments of the issue.
func (c *Client) FindComment(ctx context.Context, issue int, marker string) (string, bool, error) {
	found, ok, err := c.findComment(ctx, issue, marker)
	return found.Body, ok, err
}

// findComment returns the first comment of the issue that has marker, as
// driver.Comment.HasMarker says, and whether there is one.
func (c *Client) findComment(ctx context.Context, issue int, marker string) (comment, bool, error) {
	listed, err := c.listComments(ctx, issue)
	if err != nil {
		return comment{}, false, err
	}
	for _, cm := range listed {
		if cm.driverComment().HasMarker(marker) {
			return cm, true, nil
		}
	}
	return comment{}, false, nil
}

// listComments returns every comment of the issue, from the oldest.
func (c *Client) listComments(ctx context.Context, issue int) ([]comment, error) {
	out, err := c.run(ctx, "", "api", "--paginate", c.issuePath(issue, "comments"), "--jq", commentsJQ)
	if err != nil {
		return nil, err
	}
	var listed []comment
	scanner := bufio.NewScanner(bytes.NewReader(out))
	scanner.Buffer(nil, 16<<20)
	for scanner.Scan() {
		if len(bytes.TrimSpace(scanner.Bytes())) == 0 {
			continue
		}
		var cm comment
		if err := json.Unmarshal(scanner.Bytes(), &cm); err != nil {
			return nil, fmt.Errorf("gh api comments de #%d: salida ilegible: %w", issue, err)
		}
		listed = append(listed, cm)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("gh api comments de #%d: %w", issue, err)
	}
	return listed, nil
}

// UpsertComment implements driver.GitHub: it edits the marked comment with
// the API, or publishes a new one with `gh issue comment`. It never edits a
// comment that does not count, as driver.Comment.HasMarker says.
func (c *Client) UpsertComment(ctx context.Context, issue int, marker, body string) error {
	existing, ok, err := c.findComment(ctx, issue, marker)
	if err != nil {
		return err
	}
	if !ok {
		return c.Comment(ctx, issue, body)
	}
	payload, err := json.Marshal(map[string]string{"body": body})
	if err != nil {
		return fmt.Errorf("comentario de #%d: %w", issue, err)
	}
	path := fmt.Sprintf("repos/%s/issues/comments/%d", c.repo, existing.ID)
	_, err = c.run(ctx, string(payload), "api", "--method", "PATCH", path, "--input", "-")
	return err
}

// headPullRequestsLimit is how many pull requests of a branch the searches
// read: enough for pull requests from forks with the same branch name not to
// hide the one of the repository.
const headPullRequestsLimit = "100"

// firstOwn returns the first pull request of prs, which `gh pr list` lists
// most recent first, that is not from a fork.
func firstOwn[T any](prs []T, crossRepository func(T) bool) (T, bool) {
	for _, pr := range prs {
		if !crossRepository(pr) {
			return pr, true
		}
	}
	var zero T
	return zero, false
}

// FindPullRequest implements driver.GitHub with `gh pr list`. It only finds
// open pull requests, and ignores those from forks.
func (c *Client) FindPullRequest(ctx context.Context, branch string) (driver.PullRequest, bool, error) {
	out, err := c.run(ctx, "", "pr", "list", "--repo", c.repo, "--head", branch, "--state", "open",
		"--limit", headPullRequestsLimit, "--json", "number,url,headRefName,baseRefName,title,body,isDraft,isCrossRepository")
	if err != nil {
		return driver.PullRequest{}, false, err
	}
	type rawPR struct {
		Number            int    `json:"number"`
		URL               string `json:"url"`
		HeadRefName       string `json:"headRefName"`
		BaseRefName       string `json:"baseRefName"`
		Title             string `json:"title"`
		Body              string `json:"body"`
		IsDraft           bool   `json:"isDraft"`
		IsCrossRepository bool   `json:"isCrossRepository"`
	}
	var raw []rawPR
	if err := json.Unmarshal(out, &raw); err != nil {
		return driver.PullRequest{}, false, fmt.Errorf("gh pr list --head %s: salida ilegible: %w", branch, err)
	}
	pr, ok := firstOwn(raw, func(pr rawPR) bool { return pr.IsCrossRepository })
	if !ok {
		return driver.PullRequest{}, false, nil
	}
	return driver.PullRequest{
		Number: pr.Number,
		URL:    pr.URL,
		Branch: pr.HeadRefName,
		Base:   pr.BaseRefName,
		Title:  pr.Title,
		Body:   pr.Body,
		Draft:  pr.IsDraft,
	}, true, nil
}

// CreateDraftPullRequest implements driver.GitHub with `gh pr create
// --draft`, reading the number of the pull request from its URL.
func (c *Client) CreateDraftPullRequest(ctx context.Context, pr driver.NewPullRequest) (driver.PullRequest, error) {
	out, err := c.run(ctx, pr.Body, "pr", "create", "--repo", c.repo, "--draft",
		"--head", pr.Branch, "--base", pr.Base, "--title", pr.Title, "--body-file", "-")
	if err != nil {
		return driver.PullRequest{}, err
	}
	url := strings.TrimSpace(string(out))
	_, last, _ := strings.Cut(url, "/pull/")
	number, err := strconv.Atoi(last)
	if err != nil {
		return driver.PullRequest{}, fmt.Errorf("gh pr create: no se pudo leer el número del PR en %q", url)
	}
	return driver.PullRequest{
		Number: number,
		URL:    url,
		Branch: pr.Branch,
		Base:   pr.Base,
		Title:  pr.Title,
		Body:   pr.Body,
		Draft:  true,
	}, nil
}

// EditPullRequest implements driver.GitHub with `gh pr edit`.
func (c *Client) EditPullRequest(ctx context.Context, number int, title, body string) error {
	_, err := c.run(ctx, body, "pr", "edit", strconv.Itoa(number), "--repo", c.repo, "--title", title, "--body-file", "-")
	return err
}

// MarkReady implements driver.GitHub with `gh pr ready`.
func (c *Client) MarkReady(ctx context.Context, number int) error {
	_, err := c.run(ctx, "", "pr", "ready", strconv.Itoa(number), "--repo", c.repo)
	return err
}

func (c *Client) issuePath(issue int, endpoint string) string {
	return fmt.Sprintf("repos/%s/issues/%d/%s", c.repo, issue, endpoint)
}

// run runs gh with args and stdin and returns its standard output. A failing
// gh is an error with its standard error, wrapping driver.ErrNotFound when gh
// says the issue or pull request does not exist.
func (c *Client) run(ctx context.Context, stdin string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, c.executable, args...) //nolint:gosec // the gh executable comes from the versioned config
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		name := "gh " + strings.Join(args[:min(2, len(args))], " ")
		if strings.Contains(msg, notFound) {
			return nil, fmt.Errorf("%s: %w: %s", name, driver.ErrNotFound, msg)
		}
		return nil, fmt.Errorf("%s: %w: %s", name, err, msg)
	}
	return stdout.Bytes(), nil
}
