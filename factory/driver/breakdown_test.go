package driver_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/event-handlers/factory/driver"
)

// testTicket is a ticket of a local Breakdown.
type testTicket struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	BlockedBy []string `json:"blocked_by"`
}

// ticket returns the ticket id, blocked by blockedBy.
func ticket(id string, blockedBy ...string) testTicket {
	if blockedBy == nil {
		blockedBy = []string{}
	}
	return testTicket{ID: id, Title: "Ticket " + id, Body: "Cuerpo de " + id + ".", BlockedBy: blockedBy}
}

// ticketsJSON returns a tickets.json with tickets.
func ticketsJSON(tickets ...testTicket) string {
	data, err := json.Marshal(map[string]any{"tickets": tickets})
	if err != nil {
		panic(err)
	}
	return string(data)
}

// writeTickets writes content as the local Breakdown of the issue of env.
func writeTickets(t *testing.T, env *preflightEnv, content string) {
	t.Helper()
	dir := filepath.Join(env.repo.dir, ".factory", "issue-42")
	require.NoError(t, os.MkdirAll(dir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "tickets.json"), []byte(content), 0o600))
}

// breakdownTickets is the Breakdown of the publication tests: a has no
// dependencies, b is blocked by a, and c by a and b.
var breakdownTickets = ticketsJSON(ticket("a"), ticket("b", "a"), ticket("c", "a", "b"))

// published is a sub-issue as the tests check it.
type published struct {
	title     string
	body      string
	labels    []string
	blockedBy []int
}

// publishedBreakdown returns the sub-issues of the issue of env by number.
func publishedBreakdown(t *testing.T, env *preflightEnv) map[int]published {
	t.Helper()
	subs, err := env.github.SubIssues(t.Context(), issueNumber)
	require.NoError(t, err)
	out := map[int]published{}
	for _, s := range subs {
		out[s.Number] = published{title: env.github.title(s.Number), body: s.Body, labels: s.Labels, blockedBy: s.BlockedBy}
	}
	return out
}

// wantBreakdown is breakdownTickets published as #101, #102 and #103.
var wantBreakdown = map[int]published{
	101: {
		title:  "Ticket a",
		body:   "Cuerpo de a.\n\n<!-- factory:ticket 42/a -->\n",
		labels: []string{"ready-for-agent"},
	},
	102: {
		title:     "Ticket b",
		body:      "Cuerpo de b.\n\n<!-- factory:ticket 42/b -->\n",
		labels:    []string{"ready-for-agent"},
		blockedBy: []int{101},
	},
	103: {
		title:     "Ticket c",
		body:      "Cuerpo de c.\n\n<!-- factory:ticket 42/c -->\n",
		labels:    []string{"ready-for-agent"},
		blockedBy: []int{101, 102},
	},
}

// breakdownSummary is the part of the JSON of the Run Summary about the
// Breakdown.
type breakdownSummary struct {
	Mode    string           `json:"mode"`
	Tickets []int            `json:"tickets"`
	Resumes int              `json:"resumes"`
	Exits   []map[string]any `json:"exits"`
}

func breakdownSummaryOf(t *testing.T, env *preflightEnv) breakdownSummary {
	t.Helper()
	summaries := runSummaries(env)
	require.Len(t, summaries, 1, "one Run Summary comment")
	_, rest, ok := strings.Cut(summaries[0], "```json\n")
	require.True(t, ok)
	block, _, ok := strings.Cut(rest, "\n```")
	require.True(t, ok)
	var data breakdownSummary
	require.NoError(t, json.Unmarshal([]byte(block), &data))
	return data
}

// newPublicationEnv is the world of a publication test: once the Breakdown is
// published, the Run goes on to its first ticket, whose Implementer returns
// blocked, so the Run stops right after the publication.
func newPublicationEnv(t *testing.T) *preflightEnv {
	t.Helper()
	env := newPreflightEnv(t)
	env.runtime.fallbacks[driver.RoleImplementer] = fakeAttempt{report: blockedReport}
	return env
}

// requirePublicationStop checks that err is the stop of a Run whose
// Breakdown is published: the Run went on to the first ticket, #101, whose
// Implementer returned blocked, and integrated nothing.
func requirePublicationStop(t *testing.T, env *preflightEnv, err error) {
	t.Helper()
	require.ErrorContains(t, err, "`blocked`")
	invs := env.runtime.received(driver.RoleImplementer)
	require.NotEmpty(t, invs, "runs the first ticket")
	require.Contains(t, section(t, invs[len(invs)-1].Brief, "Ticket"), "#101:")
	require.Equal(t, []string{"main"}, branches(t, env.repo.remote), "pushes no branch")
	_, found, ferr := env.github.FindPullRequest(t.Context(), runBranch)
	require.NoError(t, ferr)
	require.False(t, found, "opens no pull request")
}

func TestPublication_PublishesTheBreakdown(t *testing.T) {
	t.Parallel()
	env := newPublicationEnv(t)
	writeTickets(t, env, breakdownTickets)

	err := driver.Run(t.Context(), env.opts)

	requirePublicationStop(t, env, err)
	require.Equal(t, wantBreakdown, publishedBreakdown(t, env))
	require.Equal(t, []string{
		"create sub-issue #101 of #42",
		"create sub-issue #102 of #42",
		"create sub-issue #103 of #42",
		"dependency #102 blocked by #101",
		"dependency #103 blocked by #101",
		"dependency #103 blocked by #102",
	}, writesWith(env.github.published(), "create sub-issue", "dependency"),
		"creates the tickets in the order of the file, then the dependencies")

	summary := breakdownSummaryOf(t, env)
	require.Equal(t, "breakdown", summary.Mode)
	require.Equal(t, []int{101, 102, 103}, summary.Tickets)
	require.Equal(t, []map[string]any{exit("implementation", "blocked")}, summary.Exits)
	require.Contains(t, runSummaries(env)[0], "**Breakdown** del issue #42, con 3 tickets", "readable block")
}

func TestPublication_CreatesTheTicketsInTheOrderOfTheFile(t *testing.T) {
	t.Parallel()
	env := newPublicationEnv(t)
	// The ids are not in alphabetical order: c, a, b.
	writeTickets(t, env, ticketsJSON(ticket("c"), ticket("a", "c"), ticket("b", "c", "a")))

	err := driver.Run(t.Context(), env.opts)

	requirePublicationStop(t, env, err)
	require.Equal(t, []string{
		"create sub-issue #101 of #42",
		"create sub-issue #102 of #42",
		"create sub-issue #103 of #42",
		"dependency #102 blocked by #101",
		"dependency #103 blocked by #101",
		"dependency #103 blocked by #102",
	}, writesWith(env.github.published(), "create sub-issue", "dependency"))
	got := publishedBreakdown(t, env)
	require.Equal(t, "Ticket c", got[101].title)
	require.Contains(t, got[101].body, "<!-- factory:ticket 42/c -->")
	require.Equal(t, "Ticket a", got[102].title)
	require.Contains(t, got[102].body, "<!-- factory:ticket 42/a -->")
	require.Equal(t, "Ticket b", got[103].title)
	require.Contains(t, got[103].body, "<!-- factory:ticket 42/b -->")
}

func TestPublication_CutHalfWayWithoutTheLocalBreakdown(t *testing.T) {
	t.Parallel()
	env := newPublicationEnv(t)
	writeTickets(t, env, breakdownTickets)
	// The first invocation publishes a and is cut on b.
	env.github.addSubIssue(driver.SubIssue{
		Number: 101, Body: wantBreakdown[101].body, Labels: wantBreakdown[101].labels,
	})
	env.github.editSubIssue(101, func(is *fakeIssue) { is.issue.Title = wantBreakdown[101].title })
	env.github.nextIssue = 101
	env.github.createErr = errors.New("HTTP 502")
	require.ErrorContains(t, driver.Run(t.Context(), env.opts), "HTTP 502")
	env.github.createErr = nil
	require.NoError(t, os.RemoveAll(filepath.Join(env.repo.dir, ".factory")))
	before := writesWith(env.github.published(), "create", "dependency", "labels")

	err := driver.Run(t.Context(), env.opts)

	require.ErrorContains(t, err, "publication")
	require.ErrorContains(t, err, "incompleta")
	require.ErrorContains(t, err, "tickets.json")
	require.Empty(t, env.runtime.received(driver.RoleImplementer), "runs no ticket")
	require.Equal(t, before, writesWith(env.github.published(), "create", "dependency", "labels"), "publishes nothing")
	for _, c := range env.github.comments() {
		require.NotContains(t, c, "factory:breakdown-published", "does not mark the Breakdown as published")
	}
	require.Equal(t, []map[string]any{exit("publication", "error"), exit("publication", "error")}, breakdownSummaryOf(t, env).Exits)

	// With the local Breakdown back, the Resume completes the publication.
	writeTickets(t, env, breakdownTickets)
	requirePublicationStop(t, env, driver.Run(t.Context(), env.opts))
	require.Equal(t, wantBreakdown, publishedBreakdown(t, env))
}

// writesWith returns the writes that start with any of prefixes, in order.
func writesWith(writes []string, prefixes ...string) []string {
	var out []string
	for _, w := range writes {
		for _, p := range prefixes {
			if strings.HasPrefix(w, p) {
				out = append(out, w)
				break
			}
		}
	}
	return out
}

func TestPublication_ResumeCompletesAPublicationCutHalfWay(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// cut makes the GitHub of env fail at the cut, after the writes of
		// the first invocation that went through.
		cut func(env *preflightEnv) func()
	}{
		{
			name: "after the first sub-issue",
			cut: func(env *preflightEnv) func() {
				// The first ticket is already published when the Run starts:
				// the first invocation fails on the second one.
				env.github.addSubIssue(driver.SubIssue{
					Number: 101, Body: "Cuerpo de a.\n\n<!-- factory:ticket 42/a -->\n", Labels: []string{"ready-for-agent"},
				})
				env.github.nextIssue = 101
				env.github.createErr = errors.New("HTTP 502")
				return func() { env.github.createErr = nil }
			},
		},
		{
			name: "after every sub-issue, before the dependencies",
			cut: func(env *preflightEnv) func() {
				env.github.dependencyErr = errors.New("HTTP 502")
				return func() { env.github.dependencyErr = nil }
			},
		},
		{
			name: "after the first dependency",
			cut: func(env *preflightEnv) func() {
				for n, p := range wantBreakdown {
					env.github.addSubIssue(driver.SubIssue{Number: n, Body: p.body, Labels: p.labels})
				}
				env.github.editSubIssue(101, func(is *fakeIssue) { is.issue.Title = "Ticket a" })
				env.github.editSubIssue(102, func(is *fakeIssue) {
					is.issue.Title = "Ticket b"
					is.blockedBy = []int{101}
				})
				env.github.editSubIssue(103, func(is *fakeIssue) { is.issue.Title = "Ticket c" })
				env.github.nextIssue = 103
				env.github.dependencyErr = errors.New("HTTP 502")
				return func() { env.github.dependencyErr = nil }
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPublicationEnv(t)
			writeTickets(t, env, breakdownTickets)
			heal := tt.cut(env)
			err := driver.Run(t.Context(), env.opts)
			require.ErrorContains(t, err, "HTTP 502", "the first invocation stops at the cut")
			require.Empty(t, env.runtime.received(driver.RoleImplementer), "runs no ticket")
			heal()

			err = driver.Run(t.Context(), env.opts)

			requirePublicationStop(t, env, err)
			got := publishedBreakdown(t, env)
			for n := range got {
				// The titles of the tickets the test published by hand.
				p := got[n]
				p.title = wantBreakdown[n].title
				got[n] = p
			}
			require.Equal(t, wantBreakdown, got, "completes the publication without duplicating sub-issues")
			summary := breakdownSummaryOf(t, env)
			require.Equal(t, 1, summary.Resumes)
			require.Equal(t, "breakdown", summary.Mode)
			require.Equal(t, []map[string]any{exit("publication", "error"), exit("implementation", "blocked")}, summary.Exits)
		})
	}
}

func TestPublication_AfterPublishing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// between is what happens on GitHub or locally after publishing.
		between func(t *testing.T, env *preflightEnv)
		want    map[int]published
		// wantTickets are the tickets of the Run Summary of the Resume.
		wantTickets []int
	}{
		{
			name:        "running again publishes nothing: every dependency already exists",
			between:     func(*testing.T, *preflightEnv) {},
			want:        wantBreakdown,
			wantTickets: []int{101, 102, 103},
		},
		{
			name: "a sub-issue edited on GitHub stays as it is",
			between: func(_ *testing.T, env *preflightEnv) {
				env.github.editSubIssue(102, func(is *fakeIssue) {
					is.issue.Title = "Ticket b, editado"
					is.issue.Body = "Otro cuerpo.\n\n<!-- factory:ticket 42/b -->\n"
					is.issue.Labels = []string{"needs-info"}
					is.state = driver.StateClosed
				})
			},
			want: map[int]published{
				101: wantBreakdown[101],
				102: {
					title:     "Ticket b, editado",
					body:      "Otro cuerpo.\n\n<!-- factory:ticket 42/b -->\n",
					labels:    []string{"needs-info"},
					blockedBy: []int{101},
				},
				103: wantBreakdown[103],
			},
			wantTickets: []int{101, 102, 103},
		},
		{
			name: "a sub-issue whose marker was edited out on GitHub is not an error",
			between: func(_ *testing.T, env *preflightEnv) {
				env.github.editSubIssue(102, func(is *fakeIssue) { is.issue.Body = "Otro cuerpo, sin marcador.\n" })
			},
			want: map[int]published{
				101: wantBreakdown[101],
				102: {
					title:     "Ticket b",
					body:      "Otro cuerpo, sin marcador.\n",
					labels:    []string{"ready-for-agent"},
					blockedBy: []int{101},
				},
				103: wantBreakdown[103],
			},
			wantTickets: []int{101, 102, 103},
		},
		{
			name: "a sub-issue whose marker was edited out, with .factory/ deleted",
			between: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				env.github.editSubIssue(102, func(is *fakeIssue) { is.issue.Body = "Otro cuerpo, sin marcador.\n" })
				require.NoError(t, os.RemoveAll(filepath.Join(env.repo.dir, ".factory")))
			},
			want: map[int]published{
				101: wantBreakdown[101],
				102: {
					title:     "Ticket b",
					body:      "Otro cuerpo, sin marcador.\n",
					labels:    []string{"ready-for-agent"},
					blockedBy: []int{101},
				},
				103: wantBreakdown[103],
			},
			wantTickets: []int{101, 102, 103},
		},
		{
			name: "a sub-issue deleted on GitHub is not created again",
			between: func(_ *testing.T, env *preflightEnv) {
				env.github.deleteIssue(103)
			},
			want:        map[int]published{101: wantBreakdown[101], 102: wantBreakdown[102]},
			wantTickets: []int{101, 102},
		},
		{
			name: "a dependency removed on GitHub is not added again",
			between: func(_ *testing.T, env *preflightEnv) {
				env.github.editSubIssue(103, func(is *fakeIssue) { is.blockedBy = []int{102} })
			},
			want: map[int]published{
				101: wantBreakdown[101],
				102: wantBreakdown[102],
				103: {title: "Ticket c", body: wantBreakdown[103].body, labels: wantBreakdown[103].labels, blockedBy: []int{102}},
			},
			wantTickets: []int{101, 102, 103},
		},
		{
			name: "with .factory/ deleted",
			between: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				require.NoError(t, os.RemoveAll(filepath.Join(env.repo.dir, ".factory")))
			},
			want:        wantBreakdown,
			wantTickets: []int{101, 102, 103},
		},
		{
			name: "with tickets.json changed",
			between: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b"), ticket("c", "b")))
			},
			want:        wantBreakdown,
			wantTickets: []int{101, 102, 103},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPublicationEnv(t)
			writeTickets(t, env, breakdownTickets)
			requirePublicationStop(t, env, driver.Run(t.Context(), env.opts))
			tt.between(t, env)
			before := writesWith(env.github.published(), "create", "dependency", "labels")

			err := driver.Run(t.Context(), env.opts)

			requirePublicationStop(t, env, err)
			require.Equal(t, before, writesWith(env.github.published(), "create", "dependency", "labels"),
				"GitHub rules: publishes nothing more")
			require.Equal(t, tt.want, publishedBreakdown(t, env))
			summary := breakdownSummaryOf(t, env)
			require.Equal(t, "breakdown", summary.Mode)
			require.Equal(t, tt.wantTickets, summary.Tickets)
			require.Equal(t, 1, summary.Resumes)
		})
	}
}

func TestPublication_ADependencyThatAlreadyExistsIsNotAnError(t *testing.T) {
	t.Parallel()
	env := newPublicationEnv(t)
	writeTickets(t, env, breakdownTickets)
	// The tickets were published and someone already added one of the
	// dependencies of the file by hand.
	for n, p := range wantBreakdown {
		env.github.addSubIssue(driver.SubIssue{Number: n, Body: p.body, Labels: p.labels})
		env.github.editSubIssue(n, func(is *fakeIssue) { is.issue.Title = p.title })
	}
	env.github.editSubIssue(103, func(is *fakeIssue) { is.blockedBy = []int{102} })

	err := driver.Run(t.Context(), env.opts)

	requirePublicationStop(t, env, err)
	require.Equal(t, wantBreakdown[102].blockedBy, publishedBreakdown(t, env)[102].blockedBy)
	require.ElementsMatch(t, wantBreakdown[103].blockedBy, publishedBreakdown(t, env)[103].blockedBy)
	require.Empty(t, writesWith(env.github.published(), "create"), "creates no sub-issue")
}
