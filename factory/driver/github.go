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
	// HasLabel reports whether the repository has the label name, however
	// many labels it has.
	HasLabel(ctx context.Context, name string) (bool, error)
	// Issue reads an issue: title, body, labels, state and the issues that
	// block it. It returns an error wrapping ErrNotFound if the issue does
	// not exist.
	Issue(ctx context.Context, number int) (Issue, error)
	// SubIssues reads the sub-issues of an issue, open and closed.
	SubIssues(ctx context.Context, issue int) ([]SubIssue, error)
	// CreateSubIssue creates an issue as a sub-issue of parent, in a single
	// step, and returns its number.
	CreateSubIssue(ctx context.Context, parent int, issue NewIssue) (int, error)
	// AddDependency makes issue blocked by blocker, as a native dependency
	// of GitHub.
	AddDependency(ctx context.Context, issue, blocker int) error
	// Comment publishes a new comment on an issue.
	Comment(ctx context.Context, issue int, body string) error
	// Comments reads every comment of an issue, from the oldest.
	Comments(ctx context.Context, issue int) ([]Comment, error)
	// EditLabels adds and removes labels of an issue.
	EditLabels(ctx context.Context, issue int, add, remove []string) error
	// FindComment returns the body of the first comment of an issue that
	// has marker, as Comment.HasMarker says, and whether there is one.
	FindComment(ctx context.Context, issue int, marker string) (string, bool, error)
	// UpsertComment replaces the body of the first comment of an issue that
	// has marker, as Comment.HasMarker says, or publishes body as a new
	// comment if there is none. body must start with marker.
	UpsertComment(ctx context.Context, issue int, marker, body string) error
	// FindPullRequest returns the most recent open pull request from this
	// repository whose head is branch, ignoring pull requests from forks, and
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
	Number int
	Title  string
	Body   string
	Labels []string
	// State is StateOpen or StateClosed.
	State string
	// BlockedBy are the issues that block it, as native dependencies of
	// GitHub.
	BlockedBy []Blocker
}

// Blocker is an issue that blocks another one, in its repo or in any other.
type Blocker struct {
	// Repo is the repo of the blocker, as owner/name.
	Repo   string
	Number int
	// State is StateOpen or StateClosed, whatever the reason it was closed
	// for.
	State string
}

// The states of an issue.
const (
	StateOpen   = "open"
	StateClosed = "closed"
)

// Comment is a comment of an issue as the Driver reads it.
type Comment struct {
	// Author is the login of its author.
	Author string
	// Association is the relation of its author with the repo, as GitHub
	// names it: AssociationOwner, AssociationMember, AssociationCollaborator
	// or any other, for an author without permissions on the repo.
	Association string
	Body        string
}

// The associations of the authors with permissions on the repo.
const (
	AssociationOwner        = "OWNER"
	AssociationMember       = "MEMBER"
	AssociationCollaborator = "COLLABORATOR"
)

// SubIssue is a sub-issue as the Driver reads it.
type SubIssue struct {
	Number int
	Body   string
	Labels []string
	// State is StateOpen or StateClosed.
	State string
	// BlockedBy are the numbers of the issues that block it.
	BlockedBy []int
}

// NewIssue is what it takes to create an issue.
type NewIssue struct {
	Title  string
	Body   string
	Labels []string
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
