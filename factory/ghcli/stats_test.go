package ghcli_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/stats"
)

func TestClient_CommentsWithMarker(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"id":3001,"issue_url":"https://api.github.com/repos/owner/repo/issues/12","body":"<!-- m -->\nel summary","updated_at":"2026-12-01T10:00:00Z","association":"OWNER"}
{"id":3002,"issue_url":"https://api.github.com/repos/owner/repo/issues/13","body":"otro comentario","updated_at":"2026-12-01T11:00:00Z","association":"OWNER"}

{"id":3003,"issue_url":"https://api.github.com/repos/owner/repo/issues/7","body":" <!-- m -->\notro summary","updated_at":"2026-12-02T09:30:00Z","association":"MEMBER"}
{"id":3004,"issue_url":"https://api.github.com/repos/owner/repo/issues/8","body":"<!-- m -->\nde un colaborador","updated_at":"2026-12-02T10:30:00Z","association":"COLLABORATOR"}
`)

	comments, err := newClient(f).CommentsWithMarker(t.Context(), "<!-- m -->")

	require.NoError(t, err)
	require.Equal(t, []stats.Comment{
		{ID: 3001, Issue: 12, Body: "<!-- m -->\nel summary", UpdatedAt: "2026-12-01T10:00:00Z"},
		{ID: 3003, Issue: 7, Body: " <!-- m -->\notro summary", UpdatedAt: "2026-12-02T09:30:00Z"},
		{ID: 3004, Issue: 8, Body: "<!-- m -->\nde un colaborador", UpdatedAt: "2026-12-02T10:30:00Z"},
	}, comments)
	require.Equal(t, []ghCall{{args: []string{
		"api", "--paginate", "repos/" + repo + "/issues/comments?per_page=100",
		"--jq", ".[] | {id, issue_url, body, updated_at, association: .author_association}",
	}}}, f.calls(t))
}

// A Run Summary that does not count does not appear: not one of an author
// without permissions on the repo, not one with the marker in the middle. One
// of them before the real one of the same issue does not cover it.
func TestClient_CommentsWithMarker_LeavesOutTheOnesThatDoNotCount(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"id":3001,"issue_url":"https://api.github.com/repos/owner/repo/issues/12","body":"<!-- m -->\najeno","updated_at":"2026-12-01T10:00:00Z","association":"NONE"}
{"id":3002,"issue_url":"https://api.github.com/repos/owner/repo/issues/12","body":"nombra <!-- m --> en el medio","updated_at":"2026-12-01T10:30:00Z","association":"OWNER"}
{"id":3003,"issue_url":"https://api.github.com/repos/owner/repo/issues/12","body":"<!-- m -->\npropio","updated_at":"2026-12-01T11:00:00Z","association":"OWNER"}
`)

	comments, err := newClient(f).CommentsWithMarker(t.Context(), "<!-- m -->")

	require.NoError(t, err)
	require.Equal(t, []stats.Comment{
		{ID: 3003, Issue: 12, Body: "<!-- m -->\npropio", UpdatedAt: "2026-12-01T11:00:00Z"},
	}, comments)
}

func TestClient_CommentsWithMarker_Fails(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.fail(t, 1, 1, "HTTP 502: Bad Gateway")

	_, err := newClient(f).CommentsWithMarker(t.Context(), "<!-- m -->")

	require.ErrorContains(t, err, "HTTP 502: Bad Gateway")
}

func TestClient_CommentsWithMarker_UnreadableOutput(t *testing.T) {
	t.Parallel()

	for name, stdout := range map[string]string{
		"not JSON":          "no es JSON\n",
		"an issue_url bad":  `{"issue_url":"https://api.github.com/repos/owner/repo/issues/x","body":"<!-- m -->","association":"OWNER"}` + "\n",
		"no number in path": `{"issue_url":"","body":"<!-- m -->","association":"OWNER"}` + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeGH(t)
			f.respond(t, 1, stdout)

			_, err := newClient(f).CommentsWithMarker(t.Context(), "<!-- m -->")

			require.ErrorContains(t, err, "salida ilegible")
		})
	}
}

func TestClient_LastPullRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		stdout string
		want   stats.PullRequest
	}{
		{name: "open", stdout: `[{"number":7,"state":"OPEN"}]`, want: stats.PullRequest{Number: 7, State: stats.PullRequestOpen}},
		{name: "merged", stdout: `[{"number":7,"state":"MERGED"}]`, want: stats.PullRequest{Number: 7, State: stats.PullRequestMerged}},
		{name: "closed", stdout: `[{"number":7,"state":"CLOSED"}]`, want: stats.PullRequest{Number: 7, State: stats.PullRequestClosed}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeGH(t)
			f.respond(t, 1, tt.stdout)

			pr, ok, err := newClient(f).LastPullRequest(t.Context(), "factory/issue-42")

			require.NoError(t, err)
			require.True(t, ok)
			require.Equal(t, tt.want, pr)
			require.Equal(t, []ghCall{{args: []string{
				"pr", "list", "--repo", repo, "--head", "factory/issue-42", "--state", "all",
				"--limit", "100", "--json", "number,state,isCrossRepository",
			}}}, f.calls(t))
		})
	}
}

func TestClient_LastPullRequest_SkipsForks(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `[{"number":9,"state":"OPEN","isCrossRepository":true},{"number":7,"state":"MERGED","isCrossRepository":false}]`)

	pr, ok, err := newClient(f).LastPullRequest(t.Context(), "factory/issue-42")

	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, stats.PullRequest{Number: 7, State: stats.PullRequestMerged}, pr)
}

func TestClient_LastPullRequest_OnlyForks(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `[{"number":9,"state":"OPEN","isCrossRepository":true}]`)

	_, ok, err := newClient(f).LastPullRequest(t.Context(), "factory/issue-42")

	require.NoError(t, err)
	require.False(t, ok)
}

func TestClient_LastPullRequest_None(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `[]`)

	_, ok, err := newClient(f).LastPullRequest(t.Context(), "factory/issue-42")

	require.NoError(t, err)
	require.False(t, ok)
}

func TestClient_LastPullRequest_Fails(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.fail(t, 1, 1, "HTTP 502: Bad Gateway")

	_, _, err := newClient(f).LastPullRequest(t.Context(), "factory/issue-42")

	require.ErrorContains(t, err, "HTTP 502: Bad Gateway")
}

func TestClient_PullRequestCommits(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"sha":"aaa","parents":["p1"],"message":"Refs #4: algo\n\nFactory-Run: 4"}
{"sha":"bbb","parents":["aaa","p2"],"message":"Merge branch 'main'"}
`)

	commits, err := newClient(f).PullRequestCommits(t.Context(), 21)

	require.NoError(t, err)
	require.Equal(t, []stats.Commit{
		{SHA: "aaa", Parents: []string{"p1"}, Message: "Refs #4: algo\n\nFactory-Run: 4"},
		{SHA: "bbb", Parents: []string{"aaa", "p2"}, Message: "Merge branch 'main'"},
	}, commits)
	require.Equal(t, []ghCall{{args: []string{
		"api", "--paginate", "repos/" + repo + "/pulls/21/commits?per_page=100",
		"--jq", ".[] | {sha, parents: [.parents[].sha], message: .commit.message}",
	}}}, f.calls(t))
}

func TestClient_PullRequestCommits_Fails(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.fail(t, 1, 1, "HTTP 502: Bad Gateway")

	_, err := newClient(f).PullRequestCommits(t.Context(), 21)

	require.ErrorContains(t, err, "HTTP 502: Bad Gateway")
}

func TestClient_PullRequestCommits_UnreadableOutput(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, "no es JSON\n")

	_, err := newClient(f).PullRequestCommits(t.Context(), 21)

	require.ErrorContains(t, err, "salida ilegible")
}

func TestClient_LastPullRequest_UnreadableOutput(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `no es JSON`)

	_, _, err := newClient(f).LastPullRequest(t.Context(), "factory/issue-42")

	require.ErrorContains(t, err, "salida ilegible")
}
