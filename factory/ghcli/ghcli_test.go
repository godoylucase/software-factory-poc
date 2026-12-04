package ghcli_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/event-handlers/factory/driver"
	"github.com/godoylucase/event-handlers/factory/ghcli"
)

const repo = "owner/repo"

func newClient(f *fakeGH) *ghcli.Client {
	return ghcli.New(driver.GitHubConfig{Executable: f.path, Repo: repo})
}

func TestClient_CheckAuth(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)

	require.NoError(t, newClient(f).CheckAuth(t.Context()))

	require.Equal(t, []ghCall{{args: []string{"auth", "status"}}}, f.calls(t))
}

func TestClient_CheckAuth_NotLoggedIn(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.fail(t, 1, 1, "You are not logged into any GitHub hosts.")

	err := newClient(f).CheckAuth(t.Context())

	require.ErrorContains(t, err, "You are not logged into any GitHub hosts.")
}

func TestClient_Issue(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"number":42,"title":"Algo","body":"## Testing Decisions\n","labels":[{"name":"ready-for-agent"},{"name":"bug"}]}`)
	f.respond(t, 2, "43\n44\n")

	issue, err := newClient(f).Issue(t.Context(), 42)

	require.NoError(t, err)
	require.Equal(t, driver.Issue{
		Number:    42,
		Title:     "Algo",
		Body:      "## Testing Decisions\n",
		Labels:    []string{"ready-for-agent", "bug"},
		SubIssues: []int{43, 44},
	}, issue)
	require.Equal(t, []ghCall{
		{args: []string{"issue", "view", "42", "--repo", repo, "--json", "number,title,body,labels"}},
		{args: []string{"api", "--paginate", "repos/owner/repo/issues/42/sub_issues", "--jq", ".[].number"}},
	}, f.calls(t))
}

func TestClient_Issue_WithoutSubIssues(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"number":42,"title":"Algo","body":"","labels":[]}`)

	issue, err := newClient(f).Issue(t.Context(), 42)

	require.NoError(t, err)
	require.Empty(t, issue.SubIssues)
	require.Empty(t, issue.Labels)
}

func TestClient_Issue_NotFound(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.fail(t, 1, 1, "GraphQL: Could not resolve to an issue or pull request with the number of 7. (repository.issue)")

	_, err := newClient(f).Issue(t.Context(), 7)

	require.ErrorIs(t, err, driver.ErrNotFound)
	require.Len(t, f.calls(t), 1)
}

func TestClient_Issue_UnreadableOutput(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `not json`)

	_, err := newClient(f).Issue(t.Context(), 42)

	require.Error(t, err)
	require.NotErrorIs(t, err, driver.ErrNotFound)
}

func TestClient_Issue_UnreadableSubIssues(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"number":42,"title":"Algo","body":"","labels":[]}`)
	f.respond(t, 2, "43\nfoo\n")

	_, err := newClient(f).Issue(t.Context(), 42)

	require.ErrorContains(t, err, "foo")
}

func TestClient_Comment(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)

	require.NoError(t, newClient(f).Comment(t.Context(), 42, "una pregunta\ncon dos líneas"))

	require.Equal(t, []ghCall{{
		args:  []string{"issue", "comment", "42", "--repo", repo, "--body-file", "-"},
		stdin: "una pregunta\ncon dos líneas",
	}}, f.calls(t))
}

func TestClient_EditLabels(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)

	err := newClient(f).EditLabels(t.Context(), 42, []string{"needs-info"}, []string{"ready-for-agent", "bug"})

	require.NoError(t, err)
	require.Equal(t, []ghCall{{args: []string{
		"issue", "edit", "42", "--repo", repo,
		"--add-label", "needs-info",
		"--remove-label", "ready-for-agent", "--remove-label", "bug",
	}}}, f.calls(t))
}

func TestClient_EditLabels_NothingToChange(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)

	require.NoError(t, newClient(f).EditLabels(t.Context(), 42, nil, nil))

	require.Empty(t, f.calls(t))
}

// comments is the output of the comments listing: one JSON object per line.
const comments = `{"id":11,"body":"un comentario"}
{"id":12,"body":"<!-- run-summary -->\nviejo"}
{"id":13,"body":"<!-- run-summary --> otro"}
`

func TestClient_FindComment(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, comments)

	body, ok, err := newClient(f).FindComment(t.Context(), 42, "<!-- run-summary -->")

	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "<!-- run-summary -->\nviejo", body)
	require.Equal(t, []ghCall{{args: []string{
		"api", "--paginate", "repos/owner/repo/issues/42/comments", "--jq", ".[] | {id, body}",
	}}}, f.calls(t))
}

func TestClient_FindComment_None(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"id":11,"body":"un comentario"}`+"\n")

	_, ok, err := newClient(f).FindComment(t.Context(), 42, "<!-- run-summary -->")

	require.NoError(t, err)
	require.False(t, ok)
}

func TestClient_UpsertComment_UpdatesTheMarkedComment(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, comments)

	err := newClient(f).UpsertComment(t.Context(), 42, "<!-- run-summary -->", "<!-- run-summary -->\nnuevo")

	require.NoError(t, err)
	calls := f.calls(t)
	require.Len(t, calls, 2)
	require.Equal(t, []string{"api", "--method", "PATCH", "repos/owner/repo/issues/comments/12", "--input", "-"}, calls[1].args)
	var payload map[string]string
	require.NoError(t, json.Unmarshal([]byte(calls[1].stdin), &payload))
	require.Equal(t, map[string]string{"body": "<!-- run-summary -->\nnuevo"}, payload)
}

func TestClient_UpsertComment_CreatesItWhenThereIsNone(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"id":11,"body":"un comentario"}`+"\n")

	err := newClient(f).UpsertComment(t.Context(), 42, "<!-- run-summary -->", "<!-- run-summary -->\nnuevo")

	require.NoError(t, err)
	calls := f.calls(t)
	require.Len(t, calls, 2)
	require.Equal(t, ghCall{
		args:  []string{"issue", "comment", "42", "--repo", repo, "--body-file", "-"},
		stdin: "<!-- run-summary -->\nnuevo",
	}, calls[1])
}

func TestClient_FindPullRequest(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `[{"number":7,"url":"https://github.com/owner/repo/pull/7","headRefName":"factory/issue-42","baseRefName":"main","title":"feat: algo","body":"Closes #42","isDraft":true}]`)

	pr, ok, err := newClient(f).FindPullRequest(t.Context(), "factory/issue-42")

	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, driver.PullRequest{
		Number: 7,
		URL:    "https://github.com/owner/repo/pull/7",
		Branch: "factory/issue-42",
		Base:   "main",
		Title:  "feat: algo",
		Body:   "Closes #42",
		Draft:  true,
	}, pr)
	require.Equal(t, []ghCall{{args: []string{
		"pr", "list", "--repo", repo, "--head", "factory/issue-42", "--state", "open",
		"--json", "number,url,headRefName,baseRefName,title,body,isDraft",
	}}}, f.calls(t))
}

func TestClient_FindPullRequest_None(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `[]`)

	_, ok, err := newClient(f).FindPullRequest(t.Context(), "factory/issue-42")

	require.NoError(t, err)
	require.False(t, ok)
}

func TestClient_CreateDraftPullRequest(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, "https://github.com/owner/repo/pull/7\n")

	pr, err := newClient(f).CreateDraftPullRequest(t.Context(), driver.NewPullRequest{
		Branch: "factory/issue-42",
		Base:   "main",
		Title:  "feat: algo",
		Body:   "Closes #42",
	})

	require.NoError(t, err)
	require.Equal(t, driver.PullRequest{
		Number: 7,
		URL:    "https://github.com/owner/repo/pull/7",
		Branch: "factory/issue-42",
		Base:   "main",
		Title:  "feat: algo",
		Body:   "Closes #42",
		Draft:  true,
	}, pr)
	require.Equal(t, []ghCall{{
		args: []string{
			"pr", "create", "--repo", repo, "--draft",
			"--head", "factory/issue-42", "--base", "main", "--title", "feat: algo", "--body-file", "-",
		},
		stdin: "Closes #42",
	}}, f.calls(t))
}

func TestClient_CreateDraftPullRequest_UnreadableURL(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, "listo\n")

	_, err := newClient(f).CreateDraftPullRequest(t.Context(), driver.NewPullRequest{Branch: "b", Base: "main"})

	require.ErrorContains(t, err, "listo")
}

func TestClient_EditPullRequest(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)

	require.NoError(t, newClient(f).EditPullRequest(t.Context(), 7, "feat: otro", "cuerpo\nnuevo"))

	require.Equal(t, []ghCall{{
		args:  []string{"pr", "edit", "7", "--repo", repo, "--title", "feat: otro", "--body-file", "-"},
		stdin: "cuerpo\nnuevo",
	}}, f.calls(t))
}

func TestClient_MarkReady(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)

	require.NoError(t, newClient(f).MarkReady(t.Context(), 7))

	require.Equal(t, []ghCall{{args: []string{"pr", "ready", "7", "--repo", repo}}}, f.calls(t))
}

func TestClient_MapsAFailingGhToAnError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		call func(ctx context.Context, c *ghcli.Client) error
	}{
		{"Issue", func(ctx context.Context, c *ghcli.Client) error { _, err := c.Issue(ctx, 42); return err }},
		{"Comment", func(ctx context.Context, c *ghcli.Client) error { return c.Comment(ctx, 42, "x") }},
		{"EditLabels", func(ctx context.Context, c *ghcli.Client) error {
			return c.EditLabels(ctx, 42, []string{"a"}, nil)
		}},
		{"FindComment", func(ctx context.Context, c *ghcli.Client) error {
			_, _, err := c.FindComment(ctx, 42, "m")
			return err
		}},
		{"UpsertComment", func(ctx context.Context, c *ghcli.Client) error { return c.UpsertComment(ctx, 42, "m", "m") }},
		{"FindPullRequest", func(ctx context.Context, c *ghcli.Client) error {
			_, _, err := c.FindPullRequest(ctx, "b")
			return err
		}},
		{"CreateDraftPullRequest", func(ctx context.Context, c *ghcli.Client) error {
			_, err := c.CreateDraftPullRequest(ctx, driver.NewPullRequest{Branch: "b", Base: "main"})
			return err
		}},
		{"EditPullRequest", func(ctx context.Context, c *ghcli.Client) error { return c.EditPullRequest(ctx, 7, "t", "b") }},
		{"MarkReady", func(ctx context.Context, c *ghcli.Client) error { return c.MarkReady(ctx, 7) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeGH(t)
			f.fail(t, 1, 1, "HTTP 502: Bad Gateway")

			err := tt.call(t.Context(), newClient(f))

			require.ErrorContains(t, err, "HTTP 502: Bad Gateway")
			require.NotErrorIs(t, err, driver.ErrNotFound)
		})
	}
}

func TestClient_MissingExecutable(t *testing.T) {
	t.Parallel()
	c := ghcli.New(driver.GitHubConfig{Executable: t.TempDir() + "/absent/gh", Repo: repo})

	err := c.CheckAuth(t.Context())

	require.Error(t, err)
	require.NotErrorIs(t, err, driver.ErrNotFound)
}
