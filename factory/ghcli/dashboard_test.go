package ghcli_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/dashboard"
)

func TestClient_OpenIssuesWithLabel(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `[{"number":4},{"number":9}]`)

	issues, err := newClient(f).OpenIssuesWithLabel(t.Context(), "ready-for-agent")

	require.NoError(t, err)
	require.Equal(t, []int{4, 9}, issues)
	require.Equal(t, []ghCall{{args: []string{
		"issue", "list", "--repo", repo, "--label", "ready-for-agent", "--state", "open",
		"--limit", "1000", "--json", "number",
	}}}, f.calls(t))
}

func TestClient_OpenIssuesWithLabel_Fails(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.fail(t, 1, 1, "HTTP 502: Bad Gateway")

	_, err := newClient(f).OpenIssuesWithLabel(t.Context(), "needs-info")

	require.ErrorContains(t, err, "HTTP 502: Bad Gateway")
}

func TestClient_OpenIssuesWithLabel_UnreadableOutput(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `no es JSON`)

	_, err := newClient(f).OpenIssuesWithLabel(t.Context(), "needs-info")

	require.ErrorContains(t, err, "salida ilegible")
}

func TestClient_PullRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		stdout string
		want   dashboard.PullRequest
	}{
		{
			name:   "open",
			stdout: `[{"url":"https://github.com/owner/repo/pull/7","state":"OPEN","isDraft":false}]`,
			want:   dashboard.PullRequest{URL: "https://github.com/owner/repo/pull/7", State: dashboard.PullRequestOpen},
		},
		{
			name:   "draft",
			stdout: `[{"url":"https://github.com/owner/repo/pull/7","state":"OPEN","isDraft":true}]`,
			want:   dashboard.PullRequest{URL: "https://github.com/owner/repo/pull/7", State: dashboard.PullRequestOpen, Draft: true},
		},
		{
			name:   "merged",
			stdout: `[{"url":"https://github.com/owner/repo/pull/7","state":"MERGED","isDraft":false}]`,
			want:   dashboard.PullRequest{URL: "https://github.com/owner/repo/pull/7", State: dashboard.PullRequestMerged},
		},
		{
			name:   "closed",
			stdout: `[{"url":"https://github.com/owner/repo/pull/7","state":"CLOSED","isDraft":false}]`,
			want:   dashboard.PullRequest{URL: "https://github.com/owner/repo/pull/7", State: dashboard.PullRequestClosed},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeGH(t)
			f.respond(t, 1, tt.stdout)

			pr, ok, err := newClient(f).PullRequest(t.Context(), "factory/issue-42", "trunk")

			require.NoError(t, err)
			require.True(t, ok)
			require.Equal(t, tt.want, pr)
			require.Equal(t, []ghCall{{args: []string{
				"pr", "list", "--repo", repo, "--head", "factory/issue-42", "--base", "trunk", "--state", "all",
				"--limit", "100", "--json", "url,state,isDraft,isCrossRepository",
			}}}, f.calls(t))
		})
	}
}

func TestClient_PullRequest_SkipsForks(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `[
		{"url":"https://github.com/owner/repo/pull/9","state":"OPEN","isDraft":false,"isCrossRepository":true},
		{"url":"https://github.com/owner/repo/pull/7","state":"MERGED","isDraft":false,"isCrossRepository":false}
	]`)

	pr, ok, err := newClient(f).PullRequest(t.Context(), "factory/issue-42", "trunk")

	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, dashboard.PullRequest{URL: "https://github.com/owner/repo/pull/7", State: dashboard.PullRequestMerged}, pr)
}

func TestClient_PullRequest_OnlyForks(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `[{"url":"https://github.com/owner/repo/pull/9","state":"OPEN","isDraft":false,"isCrossRepository":true}]`)

	_, ok, err := newClient(f).PullRequest(t.Context(), "factory/issue-42", "trunk")

	require.NoError(t, err)
	require.False(t, ok)
}

func TestClient_PullRequest_None(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `[]`)

	_, ok, err := newClient(f).PullRequest(t.Context(), "factory/issue-42", "trunk")

	require.NoError(t, err)
	require.False(t, ok)
}

func TestClient_PullRequest_Fails(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.fail(t, 1, 1, "HTTP 502: Bad Gateway")

	_, _, err := newClient(f).PullRequest(t.Context(), "factory/issue-42", "trunk")

	require.ErrorContains(t, err, "HTTP 502: Bad Gateway")
}

func TestClient_PullRequest_UnreadableOutput(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `no es JSON`)

	_, _, err := newClient(f).PullRequest(t.Context(), "factory/issue-42", "trunk")

	require.ErrorContains(t, err, "salida ilegible")
}
