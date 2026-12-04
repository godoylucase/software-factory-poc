package driver

import (
	"context"
	"errors"
)

// GitHub is what the Driver needs from GitHub. git is used for real, without
// a port; GitHub goes through this one so the tests run against a fake.
type GitHub interface {
	// CheckAuth fails if the client is not authenticated.
	CheckAuth(ctx context.Context) error
	// Issue reads an issue: body, labels and sub-issues. It returns an error
	// wrapping ErrNotFound if the issue does not exist.
	Issue(ctx context.Context, number int) (Issue, error)
	// Comment publishes a new comment on an issue.
	Comment(ctx context.Context, issue int, body string) error
	// EditLabels adds and removes labels of an issue.
	EditLabels(ctx context.Context, issue int, add, remove []string) error
	// FindComment returns the body of the first comment of an issue that
	// contains marker, and whether there is one.
	FindComment(ctx context.Context, issue int, marker string) (string, bool, error)
	// UpsertComment replaces the body of the first comment of an issue that
	// contains marker, or publishes body as a new comment if there is none.
	// body must contain marker.
	UpsertComment(ctx context.Context, issue int, marker, body string) error
	// FindPullRequest returns the open pull request whose head is branch, and
	// whether there is one.
	FindPullRequest(ctx context.Context, branch string) (PullRequest, bool, error)
	// CreateDraftPullRequest opens a draft pull request.
	CreateDraftPullRequest(ctx context.Context, pr NewPullRequest) (PullRequest, error)
	// EditPullRequest replaces the title and the body of a pull request.
	EditPullRequest(ctx context.Context, number int, title, body string) error
	// MarkReady marks a draft pull request as ready for review.
	MarkReady(ctx context.Context, number int) error
}

// ErrNotFound is wrapped by the errors of a GitHub that does not find what
// it was asked for.
var ErrNotFound = errors.New("not found")

// Issue is an issue as the Driver reads it.
type Issue struct {
	Number    int
	Title     string
	Body      string
	Labels    []string
	SubIssues []int
}

// PullRequest is a pull request as the Driver reads it.
type PullRequest struct {
	Number int
	URL    string
	Branch string
	Base   string
	Title  string
	Body   string
	Draft  bool
}

// NewPullRequest is what it takes to open a pull request.
type NewPullRequest struct {
	Branch string
	Base   string
	Title  string
	Body   string
}
