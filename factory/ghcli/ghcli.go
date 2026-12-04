// Package ghcli is the real GitHub of the Driver: an adapter of driver.GitHub
// that runs the gh executable.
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

	"github.com/godoylucase/event-handlers/factory/driver"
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

// Issue implements driver.GitHub with `gh issue view` and the sub-issues
// endpoint of the API.
func (c *Client) Issue(ctx context.Context, number int) (driver.Issue, error) {
	n := strconv.Itoa(number)
	out, err := c.run(ctx, "", "issue", "view", n, "--repo", c.repo, "--json", "number,title,body,labels")
	if err != nil {
		return driver.Issue{}, err
	}
	var raw struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Body   string `json:"body"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return driver.Issue{}, fmt.Errorf("gh issue view %d: salida ilegible: %w", number, err)
	}
	issue := driver.Issue{Number: raw.Number, Title: raw.Title, Body: raw.Body}
	for _, l := range raw.Labels {
		issue.Labels = append(issue.Labels, l.Name)
	}

	out, err = c.run(ctx, "", "api", "--paginate", c.issuePath(number, "sub_issues"), "--jq", ".[].number")
	if err != nil {
		return driver.Issue{}, err
	}
	for line := range strings.Lines(string(out)) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		sub, err := strconv.Atoi(line)
		if err != nil {
			return driver.Issue{}, fmt.Errorf("gh api sub_issues de #%d: número ilegible %q", number, line)
		}
		issue.SubIssues = append(issue.SubIssues, sub)
	}
	return issue, nil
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

type comment struct {
	ID   int64  `json:"id"`
	Body string `json:"body"`
}

// FindComment implements driver.GitHub by listing the comments of the issue.
func (c *Client) FindComment(ctx context.Context, issue int, marker string) (string, bool, error) {
	found, ok, err := c.findComment(ctx, issue, marker)
	return found.Body, ok, err
}

func (c *Client) findComment(ctx context.Context, issue int, marker string) (comment, bool, error) {
	out, err := c.run(ctx, "", "api", "--paginate", c.issuePath(issue, "comments"), "--jq", ".[] | {id, body}")
	if err != nil {
		return comment{}, false, err
	}
	scanner := bufio.NewScanner(bytes.NewReader(out))
	scanner.Buffer(nil, 16<<20)
	for scanner.Scan() {
		if len(bytes.TrimSpace(scanner.Bytes())) == 0 {
			continue
		}
		var cm comment
		if err := json.Unmarshal(scanner.Bytes(), &cm); err != nil {
			return comment{}, false, fmt.Errorf("gh api comments de #%d: salida ilegible: %w", issue, err)
		}
		if strings.Contains(cm.Body, marker) {
			return cm, true, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return comment{}, false, fmt.Errorf("gh api comments de #%d: %w", issue, err)
	}
	return comment{}, false, nil
}

// UpsertComment implements driver.GitHub: it edits the marked comment with
// the API, or publishes a new one with `gh issue comment`.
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

// FindPullRequest implements driver.GitHub with `gh pr list`. It only finds
// open pull requests.
func (c *Client) FindPullRequest(ctx context.Context, branch string) (driver.PullRequest, bool, error) {
	out, err := c.run(ctx, "", "pr", "list", "--repo", c.repo, "--head", branch, "--state", "open",
		"--json", "number,url,headRefName,baseRefName,title,body,isDraft")
	if err != nil {
		return driver.PullRequest{}, false, err
	}
	var raw []struct {
		Number      int    `json:"number"`
		URL         string `json:"url"`
		HeadRefName string `json:"headRefName"`
		BaseRefName string `json:"baseRefName"`
		Title       string `json:"title"`
		Body        string `json:"body"`
		IsDraft     bool   `json:"isDraft"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return driver.PullRequest{}, false, fmt.Errorf("gh pr list --head %s: salida ilegible: %w", branch, err)
	}
	if len(raw) == 0 {
		return driver.PullRequest{}, false, nil
	}
	pr := raw[0]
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
