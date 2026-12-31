package ghcli_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/ghcli"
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
	f.respond(t, 1, `{"number":42,"title":"Algo","body":"## Testing Decisions\n",`+
		`"labels":{"nodes":[{"name":"ready-for-agent"},{"name":"bug"}]},"state":"OPEN",`+
		`"blockedBy":{"nodes":[{"number":41,"state":"OPEN","repository":{"nameWithOwner":"owner/repo"}},`+
		`{"number":40,"state":"CLOSED","repository":{"nameWithOwner":"owner/repo"}}]}}`)

	issue, err := newClient(f).Issue(t.Context(), 42)

	require.NoError(t, err)
	require.Equal(t, driver.Issue{
		Number: 42,
		Title:  "Algo",
		Body:   "## Testing Decisions\n",
		Labels: []string{"ready-for-agent", "bug"},
		State:  driver.StateOpen,
		BlockedBy: []driver.Blocker{
			{Repo: "owner/repo", Number: 41, State: driver.StateOpen},
			{Repo: "owner/repo", Number: 40, State: driver.StateClosed},
		},
	}, issue)
	calls := f.calls(t)
	require.Len(t, calls, 1)
	args := calls[0].args
	require.Equal(t, []string{"api", "graphql", "-F", "owner=owner", "-F", "name=repo", "-F", "number=42"}, args[:8])
	require.Equal(t, "-f", args[8])
	require.True(t, strings.HasPrefix(args[9], "query="), args[9])
	for _, field := range []string{"issueOrPullRequest", "title", "body", "state", "labels", "blockedBy", "number state repository { nameWithOwner }"} {
		require.Contains(t, args[9], field)
	}
	require.Equal(t, []string{"--jq", ".data.repository.issueOrPullRequest"}, args[10:])
}

// A blocker of another repo comes with its repo and its own state, in the
// same query: the number alone would name an issue of the repo of the Run.
func TestClient_Issue_BlockedByAnIssueOfAnotherRepo(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"number":42,"title":"Algo","body":"","labels":{"nodes":[]},"state":"OPEN",`+
		`"blockedBy":{"nodes":[{"number":41,"state":"OPEN","repository":{"nameWithOwner":"other/elsewhere"}},`+
		`{"number":41,"state":"CLOSED","repository":{"nameWithOwner":"owner/repo"}}]}}`)

	issue, err := newClient(f).Issue(t.Context(), 42)

	require.NoError(t, err)
	require.Equal(t, []driver.Blocker{
		{Repo: "other/elsewhere", Number: 41, State: driver.StateOpen},
		{Repo: "owner/repo", Number: 41, State: driver.StateClosed},
	}, issue.BlockedBy)
	require.Len(t, f.calls(t), 1)
}

// GitHub reads a blocker closed as not planned as closed, like one closed as
// completed.
func TestClient_Issue_BlockedByAnIssueClosedAsNotPlanned(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"number":42,"title":"Algo","body":"","labels":{"nodes":[]},"state":"OPEN",`+
		`"blockedBy":{"nodes":[{"number":41,"state":"CLOSED","stateReason":"NOT_PLANNED","repository":{"nameWithOwner":"owner/repo"}}]}}`)

	issue, err := newClient(f).Issue(t.Context(), 42)

	require.NoError(t, err)
	require.Equal(t, []driver.Blocker{{Repo: "owner/repo", Number: 41, State: driver.StateClosed}}, issue.BlockedBy)
}

func TestClient_Issue_NotBlocked(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"number":42,"title":"Algo","body":"","labels":{"nodes":[]},"state":"OPEN","blockedBy":{"nodes":[]}}`)

	issue, err := newClient(f).Issue(t.Context(), 42)

	require.NoError(t, err)
	require.Empty(t, issue.BlockedBy)
}

// A pull request is not an issue: the fragment on Issue of the query reads
// nothing of it.
func TestClient_Issue_PullRequest(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{}`)

	_, err := newClient(f).Issue(t.Context(), 42)

	require.ErrorIs(t, err, driver.ErrNotFound)
}

func TestClient_Issue_Closed(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"number":7,"title":"Otro","body":"","labels":{"nodes":[]},"state":"CLOSED"}`)

	issue, err := newClient(f).Issue(t.Context(), 7)

	require.NoError(t, err)
	require.Equal(t, driver.StateClosed, issue.State)
}

func TestClient_Issue_WithoutLabels(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"number":42,"title":"Algo","body":"","labels":{"nodes":[]}}`)

	issue, err := newClient(f).Issue(t.Context(), 42)

	require.NoError(t, err)
	require.Empty(t, issue.Labels)
}

func TestClient_SubIssues(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"number":43,"body":"Cuerpo\n<!-- factory:ticket 42/a -->","state":"OPEN","labels":["ready-for-agent"],"blocked_by":[]}
{"number":44,"body":"Otro","state":"CLOSED","labels":[],"blocked_by":[43,40]}
`)

	subs, err := newClient(f).SubIssues(t.Context(), 42)

	require.NoError(t, err)
	require.Equal(t, []driver.SubIssue{
		{Number: 43, Body: "Cuerpo\n<!-- factory:ticket 42/a -->", State: driver.StateOpen, Labels: []string{"ready-for-agent"}, BlockedBy: []int{}},
		{Number: 44, Body: "Otro", State: driver.StateClosed, Labels: []string{}, BlockedBy: []int{43, 40}},
	}, subs)
	calls := f.calls(t)
	require.Len(t, calls, 1)
	args := calls[0].args
	require.Equal(t, []string{"api", "graphql", "--paginate", "-F", "owner=owner", "-F", "name=repo", "-F", "number=42"}, args[:9])
	require.Equal(t, "-f", args[9])
	require.True(t, strings.HasPrefix(args[10], "query="), args[10])
	for _, field := range []string{"subIssues", "after: $endCursor", "pageInfo", "hasNextPage", "endCursor", "body", "state", "labels", "blockedBy"} {
		require.Contains(t, args[10], field)
	}
	require.Equal(t, "--jq", args[11])
	require.Contains(t, args[12], ".data.repository.issue.subIssues.nodes[]")
}

func TestClient_SubIssues_None(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)

	subs, err := newClient(f).SubIssues(t.Context(), 42)

	require.NoError(t, err)
	require.Empty(t, subs)
}

func TestClient_SubIssues_UnreadableOutput(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, "not json\n")

	_, err := newClient(f).SubIssues(t.Context(), 42)

	require.ErrorContains(t, err, "ilegible")
}

func TestClient_SubIssues_NotFound(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.fail(t, 1, 1, "GraphQL: Could not resolve to an issue or pull request with the number of 7.")

	_, err := newClient(f).SubIssues(t.Context(), 7)

	require.ErrorIs(t, err, driver.ErrNotFound)
}

func TestClient_CreateSubIssue(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"id":"R_1","issue":{"id":"I_42"}}`)
	f.respond(t, 2, "L_ready\n")
	f.respond(t, 3, "101\n")

	number, err := newClient(f).CreateSubIssue(t.Context(), 42, driver.NewIssue{
		Title: "Ticket a", Body: "Cuerpo\n<!-- factory:ticket 42/a -->\n", Labels: []string{"ready-for-agent"},
	})

	require.NoError(t, err)
	require.Equal(t, 101, number)
	calls := f.calls(t)
	require.Len(t, calls, 3)
	ids := calls[0].args
	require.Equal(t, []string{"api", "graphql", "-F", "owner=owner", "-F", "name=repo", "-F", "number=42", "-f"}, ids[:9])
	require.Contains(t, ids[9], "repository(owner: $owner, name: $name)")
	require.Equal(t, []string{"--jq", ".data.repository"}, ids[10:])

	// The label is looked up by its name, not in a page of the labels of the
	// repository, which may not have it.
	label := calls[1].args
	require.Equal(t, []string{"api", "graphql", "-F", "owner=owner", "-F", "name=repo", "-f", "label=ready-for-agent", "-f"}, label[:9])
	require.Contains(t, label[9], "label(name: $label)")
	require.NotContains(t, label[9], "labels(")
	require.Equal(t, []string{"--jq", ".data.repository.label.id"}, label[10:])

	require.Equal(t, []string{"api", "graphql", "--input", "-", "--jq", ".data.createIssue.issue.number"}, calls[2].args)
	var payload struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	require.NoError(t, json.Unmarshal([]byte(calls[2].stdin), &payload))
	require.Contains(t, payload.Query, "createIssue")
	require.Contains(t, payload.Query, "parentIssueId: $parent")
	require.Equal(t, map[string]any{
		"repo":   "R_1",
		"parent": "I_42",
		"title":  "Ticket a",
		"body":   "Cuerpo\n<!-- factory:ticket 42/a -->\n",
		"labels": []any{"L_ready"},
	}, payload.Variables)
}

func TestClient_CreateSubIssue_UnknownLabel(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"id":"R_1","issue":{"id":"I_42"}}`)
	f.respond(t, 2, "null\n")

	_, err := newClient(f).CreateSubIssue(t.Context(), 42, driver.NewIssue{Title: "T", Body: "B", Labels: []string{"ready-for-agent"}})

	require.ErrorContains(t, err, "ready-for-agent")
	require.Len(t, f.calls(t), 2, "creates nothing")
}

func TestClient_CreateSubIssue_LabelLookupFails(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"id":"R_1","issue":{"id":"I_42"}}`)
	f.fail(t, 2, 1, "HTTP 502")

	_, err := newClient(f).CreateSubIssue(t.Context(), 42, driver.NewIssue{Title: "T", Body: "B", Labels: []string{"ready-for-agent"}})

	require.ErrorContains(t, err, "HTTP 502")
	require.Len(t, f.calls(t), 2, "creates nothing")
}

func TestClient_CreateSubIssue_Fails(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"id":"R_1","issue":{"id":"I_42"}}`)
	f.fail(t, 2, 1, "HTTP 502")

	_, err := newClient(f).CreateSubIssue(t.Context(), 42, driver.NewIssue{Title: "T", Body: "B"})

	require.ErrorContains(t, err, "HTTP 502")
}

func TestClient_CreateSubIssue_UnreadableNumber(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"id":"R_1","issue":{"id":"I_42"}}`)
	f.respond(t, 2, "null\n")

	_, err := newClient(f).CreateSubIssue(t.Context(), 42, driver.NewIssue{Title: "T", Body: "B"})

	require.ErrorContains(t, err, "null")
}

func TestClient_AddDependency(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, "987654321\n")

	require.NoError(t, newClient(f).AddDependency(t.Context(), 102, 101))

	calls := f.calls(t)
	require.Equal(t, []ghCall{
		{args: []string{"api", "repos/owner/repo/issues/101", "--jq", ".id"}},
		{args: []string{"api", "--method", "POST", "repos/owner/repo/issues/102/dependencies/blocked_by", "--input", "-"}, stdin: calls[1].stdin},
	}, calls)
	require.JSONEq(t, `{"issue_id": 987654321}`, calls[1].stdin)
}

func TestClient_AddDependency_BlockerNotFound(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.fail(t, 1, 1, "gh: Not Found (HTTP 404)")

	err := newClient(f).AddDependency(t.Context(), 102, 7)

	require.ErrorContains(t, err, "Not Found")
	require.Len(t, f.calls(t), 1, "adds nothing")
}

func TestClient_AddDependency_Fails(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, "1\n")
	f.fail(t, 2, 22, "HTTP 422")

	err := newClient(f).AddDependency(t.Context(), 102, 101)

	require.ErrorContains(t, err, "HTTP 422")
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
const comments = `{"id":11,"body":"un comentario","author":"lucia","association":"OWNER"}
{"id":12,"body":"<!-- run-summary -->\nviejo","author":"lucia","association":"OWNER"}
{"id":13,"body":"<!-- run-summary --> otro","author":"lucia","association":"OWNER"}
`

// A comment with a marker counts only if its author has permissions on the
// repo: anyone can write one on a public repo.
func TestClient_FindComment_SkipsTheOnesOfAnAuthorWithoutPermissions(t *testing.T) {
	t.Parallel()

	for _, association := range []string{driver.AssociationOwner, driver.AssociationMember, driver.AssociationCollaborator} {
		t.Run(association, func(t *testing.T) {
			t.Parallel()
			f := newFakeGH(t)
			f.respond(t, 1, `{"id":11,"body":"<!-- run-summary -->\najeno","author":"otro","association":"NONE"}
{"id":12,"body":"<!-- run-summary -->\nde un contribuidor","author":"otro","association":"CONTRIBUTOR"}
{"id":13,"body":"  <!-- run-summary -->\npropio","author":"lucia","association":"`+association+`"}
`)

			body, ok, err := newClient(f).FindComment(t.Context(), 42, "<!-- run-summary -->")

			require.NoError(t, err)
			require.True(t, ok)
			require.Equal(t, "  <!-- run-summary -->\npropio", body)
		})
	}
}

func TestClient_FindComment_NoneThatCounts(t *testing.T) {
	t.Parallel()

	for name, stdout := range map[string]string{
		"only one of an author without permissions": `{"id":11,"body":"<!-- run-summary -->\najeno","author":"otro","association":"NONE"}` + "\n",
		"the marker in the middle":                  `{"id":11,"body":"nombra <!-- run-summary --> en el medio","author":"lucia","association":"OWNER"}` + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeGH(t)
			f.respond(t, 1, stdout)

			_, ok, err := newClient(f).FindComment(t.Context(), 42, "<!-- run-summary -->")

			require.NoError(t, err)
			require.False(t, ok)
		})
	}
}

// A comment that does not count is as if it did not exist: UpsertComment
// publishes a new one and never edits it.
func TestClient_UpsertComment_CreatesItWhenOnlyOneThatDoesNotCountIsThere(t *testing.T) {
	t.Parallel()

	for name, stdout := range map[string]string{
		"of an author without permissions": `{"id":11,"body":"<!-- run-summary -->\najeno","author":"otro","association":"NONE"}` + "\n",
		"with the marker in the middle":    `{"id":11,"body":"nombra <!-- run-summary -->","author":"lucia","association":"OWNER"}` + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeGH(t)
			f.respond(t, 1, stdout)

			err := newClient(f).UpsertComment(t.Context(), 42, "<!-- run-summary -->", "<!-- run-summary -->\nnuevo")

			require.NoError(t, err)
			calls := f.calls(t)
			require.Len(t, calls, 2)
			require.Equal(t, ghCall{
				args:  []string{"issue", "comment", "42", "--repo", repo, "--body-file", "-"},
				stdin: "<!-- run-summary -->\nnuevo",
			}, calls[1])
		})
	}
}

func TestClient_FindComment(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, comments)

	body, ok, err := newClient(f).FindComment(t.Context(), 42, "<!-- run-summary -->")

	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "<!-- run-summary -->\nviejo", body)
	require.Equal(t, []ghCall{{args: []string{
		"api", "--paginate", "repos/owner/repo/issues/42/comments",
		"--jq", ".[] | {id, body, author: .user.login, association: .author_association}",
	}}}, f.calls(t))
}

// gh prints the comments of every page one after the other, one per line.
func TestClient_Comments(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `{"id":11,"body":"una pregunta\ncon dos líneas","author":"lucia","association":"OWNER"}
{"id":12,"body":"una respuesta","author":"ana","association":"COLLABORATOR"}

{"id":13,"body":"de la segunda página","author":"otro","association":"NONE"}
`)

	got, err := newClient(f).Comments(t.Context(), 42)

	require.NoError(t, err)
	require.Equal(t, []driver.Comment{
		{Author: "lucia", Association: driver.AssociationOwner, Body: "una pregunta\ncon dos líneas"},
		{Author: "ana", Association: driver.AssociationCollaborator, Body: "una respuesta"},
		{Author: "otro", Association: "NONE", Body: "de la segunda página"},
	}, got)
	require.Equal(t, []ghCall{{args: []string{
		"api", "--paginate", "repos/owner/repo/issues/42/comments",
		"--jq", ".[] | {id, body, author: .user.login, association: .author_association}",
	}}}, f.calls(t))
}

func TestClient_Comments_None(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)

	got, err := newClient(f).Comments(t.Context(), 42)

	require.NoError(t, err)
	require.Empty(t, got)
}

func TestClient_Comments_UnreadableOutput(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, "not json\n")

	_, err := newClient(f).Comments(t.Context(), 42)

	require.ErrorContains(t, err, "ilegible")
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
		"--limit", "100", "--json", "number,url,headRefName,baseRefName,title,body,isDraft,isCrossRepository",
	}}}, f.calls(t))
}

func TestClient_FindPullRequest_SkipsForks(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `[
		{"number":9,"url":"https://github.com/owner/repo/pull/9","headRefName":"factory/issue-42","baseRefName":"main","title":"ajeno","body":"","isDraft":false,"isCrossRepository":true},
		{"number":7,"url":"https://github.com/owner/repo/pull/7","headRefName":"factory/issue-42","baseRefName":"main","title":"feat: algo","body":"Closes #42","isDraft":true,"isCrossRepository":false}
	]`)

	pr, ok, err := newClient(f).FindPullRequest(t.Context(), "factory/issue-42")

	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, 7, pr.Number)
}

func TestClient_FindPullRequest_OnlyForks(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, `[{"number":9,"url":"https://github.com/owner/repo/pull/9","headRefName":"factory/issue-42","baseRefName":"main","title":"ajeno","body":"","isDraft":true,"isCrossRepository":true}]`)

	_, ok, err := newClient(f).FindPullRequest(t.Context(), "factory/issue-42")

	require.NoError(t, err)
	require.False(t, ok)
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
		{"Comments", func(ctx context.Context, c *ghcli.Client) error { _, err := c.Comments(ctx, 42); return err }},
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

func TestClient_HasLabel(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, "LA_1\n")

	ok, err := newClient(f).HasLabel(t.Context(), "needs-info")

	require.NoError(t, err)
	require.True(t, ok)
	calls := f.calls(t)
	require.Len(t, calls, 1)
	require.Equal(t, []string{"api", "graphql"}, calls[0].args[:2])
	require.Contains(t, calls[0].args, "label=needs-info", "busca la etiqueta por su nombre, no en la lista paginada")
	require.Contains(t, calls[0].args, "owner=owner")
	require.Contains(t, calls[0].args, "name=repo")
}

func TestClient_HasLabel_Missing(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.respond(t, 1, "null\n")

	ok, err := newClient(f).HasLabel(t.Context(), "needs-info")

	require.NoError(t, err)
	require.False(t, ok)
}

func TestClient_HasLabel_Fails(t *testing.T) {
	t.Parallel()
	f := newFakeGH(t)
	f.fail(t, 1, 1, "HTTP 401: Bad credentials")

	_, err := newClient(f).HasLabel(t.Context(), "needs-info")

	require.ErrorContains(t, err, "Bad credentials")
}
