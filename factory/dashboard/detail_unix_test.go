//go:build unix && !aix && !solaris

package dashboard_test

import (
	"html"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/dashboard"
	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// The lines of the log of an Attempt of the Implementer and of a Gate of a
// ticket of the Run of issue 42.
func attemptStarts(ticket int) line {
	return info("empieza el Attempt", "stage", "implementation", "role", "implementer", "ticket", ticket, "attempt", 1, "resume", 0)
}

func attemptEnds(ticket int, outcome string) line {
	return info("termina el Attempt", "stage", "implementation", "role", "implementer", "ticket", ticket, "attempt", 1, "resume", 0, "outcome", outcome)
}

func gateStarts(ticket int) line {
	return info("empieza el Gate", "stage", "implementation", "role", "implementer", "ticket", ticket, "attempt", 1, "resume", 0)
}

func gateEnds(ticket int) line {
	return info("termina el Gate", "stage", "implementation", "role", "implementer", "ticket", ticket, "attempt", 1, "resume", 0, "outcome", "ok")
}

// commitOnRunBranch commits subject with the trailer Factory-Run: run on the
// branch ref of the repo, creating it from HEAD if it does not exist.
func commitOnRunBranch(t *testing.T, repo, ref, subject, run string) {
	t.Helper()
	git(t, repo, "-c", "user.name=test", "-c", "user.email=test@example.com",
		"commit", "-q", "--allow-empty", "-m", subject, "-m", "Factory-Run: "+run)
	git(t, repo, "update-ref", ref, "HEAD")
}

// ticketRow is what the detail shows of a ticket: its status and, if
// running, who works on it.
type ticketRow struct {
	status     string
	activeRole string
}

// tickets is what the detail page shows of every ticket, by number.
func tickets(t *testing.T, body string) map[string]ticketRow {
	t.Helper()
	re := regexp.MustCompile(`(?s)<tr data-ticket="(\d+)">.*?<span class="status[^"]*">([^<]+)</span>(?: <span class="active-role mono">([^<]+)</span>)?`)
	got := map[string]ticketRow{}
	for _, m := range re.FindAllStringSubmatch(body, -1) {
		got[m[1]] = ticketRow{status: html.UnescapeString(m[2]), activeRole: m[3]}
	}
	return got
}

// issueStatus is the status of the issue the detail page shows.
func issueStatus(t *testing.T, body string) string {
	t.Helper()
	m := regexp.MustCompile(`<p class="summary">\s*<span class="status[^"]*">([^<]+)</span>`).FindStringSubmatch(body)
	require.NotNil(t, m, "the detail shows the status of the issue")
	return html.UnescapeString(m[1])
}

// breakdown publishes the Breakdown of issue 42 in gh: ticket 11 integrated,
// 12 blocked by 13, 13 blocked by 11, 14 to 16 ready to run, 17 in
// needs-info, 18 blocked by an open issue outside the Run and 19 by a closed
// one.
func breakdown(t *testing.T, repo string, gh *fakeGitHub) {
	t.Helper()
	gh.issue(driver.Issue{Number: 42, Labels: ready})
	gh.issue(driver.Issue{Number: 500})
	gh.issue(driver.Issue{Number: 501, State: driver.StateClosed})
	gh.subIssues(42,
		sub(11, "core", ready),
		sub(12, "list", ready, 13),
		sub(13, "detail", ready, 11),
		sub(14, "agent", ready),
		sub(15, "gate", ready),
		sub(16, "waits", ready),
		sub(17, "question", []string{"needs-info"}),
		sub(18, "outside-open", ready, 500),
		sub(19, "outside-closed", ready, 501),
	)
	commitOnRunBranch(t, repo, "refs/remotes/origin/"+workspace.RunBranch(42), "Refs #11: el núcleo", "42")
	// A commit of ticket 12 of another Run does not integrate it.
	commitOnRunBranch(t, repo, "refs/remotes/origin/"+workspace.RunBranch(42), "Refs #12: la lista", "7")
}

// halfDone is the log of a Breakdown half done: ticket 14 has its
// Implementer working, 15 its Gate, and 16 finished its implementation.
var halfDone = []line{
	preflightOK,
	attemptStarts(14),
	attemptStarts(15),
	attemptStarts(16),
	gateStarts(16),
	gateEnds(16),
	attemptEnds(16, "ok"),
	gateStarts(15),
}

// reviewStarts is the line of the start of the Attempt of the Reviewer of a
// Direct Run of issue 42.
var reviewStarts = info("empieza el Attempt", "stage", "review", "role", "reviewer", "ticket", 42, "attempt", 1, "resume", 0)

func TestHandler_GivesTheStatusOfTheIssueAndOfEveryTicket(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		arrange func(t *testing.T, repo string, gh *fakeGitHub)
		// issue is the status of the issue.
		issue string
		want  map[string]ticketRow
	}{
		"a live Run with a Breakdown half done": {
			arrange: func(t *testing.T, repo string, gh *fakeGitHub) {
				t.Helper()
				breakdown(t, repo, gh)
				writeLog(t, repo, 42, t0, halfDone...)
				holdLock(t, repo, 42)
			},
			issue: "en curso",
			want: map[string]ticketRow{
				"11": {status: "integrado"},
				"12": {status: "bloqueado"},
				"13": {status: "listo"},
				"14": {status: "en curso", activeRole: "Implementer"},
				"15": {status: "en curso", activeRole: "Gate"},
				"16": {status: "esperando integración"},
				"17": {status: "necesita respuesta"},
				"18": {status: "bloqueado"},
				"19": {status: "listo"},
			},
		},
		"a Breakdown that stopped": {
			arrange: func(t *testing.T, repo string, gh *fakeGitHub) {
				t.Helper()
				breakdown(t, repo, gh)
				writeLog(t, repo, 42, t0, append(halfDone, gateEnds(15), attemptEnds(15, "failed"), attemptEnds(14, "ok"), stopped)...)
			},
			// Ticket 17 waits for an answer: that needs the HumanEngineer first.
			issue: "necesita respuesta",
			want: map[string]ticketRow{
				"11": {status: "integrado"},
				"12": {status: "bloqueado"},
				"13": {status: "listo"},
				"14": {status: "frenado"},
				"15": {status: "frenado"},
				"16": {status: "frenado"},
				"17": {status: "necesita respuesta"},
				"18": {status: "bloqueado"},
				"19": {status: "listo"},
			},
		},
		"an interrupted Breakdown": {
			arrange: func(t *testing.T, repo string, gh *fakeGitHub) {
				t.Helper()
				breakdown(t, repo, gh)
				writeLog(t, repo, 42, t0, halfDone...)
			},
			issue: "necesita respuesta",
			want: map[string]ticketRow{
				"11": {status: "integrado"},
				"12": {status: "bloqueado"},
				"13": {status: "listo"},
				"14": {status: "frenado"},
				"15": {status: "frenado"},
				"16": {status: "frenado"},
				"17": {status: "necesita respuesta"},
				"18": {status: "bloqueado"},
				"19": {status: "listo"},
			},
		},
		"a Resume only counts the last start": {
			arrange: func(t *testing.T, repo string, gh *fakeGitHub) {
				t.Helper()
				breakdown(t, repo, gh)
				writeLog(t, repo, 42, t0, append(halfDone, stopped, preflightOK, attemptStarts(16))...)
				holdLock(t, repo, 42)
			},
			issue: "en curso",
			want: map[string]ticketRow{
				"11": {status: "integrado"},
				"12": {status: "bloqueado"},
				"13": {status: "listo"},
				"14": {status: "listo"},
				"15": {status: "listo"},
				"16": {status: "en curso", activeRole: "Implementer"},
				"17": {status: "necesita respuesta"},
				"18": {status: "bloqueado"},
				"19": {status: "listo"},
			},
		},
		"a running Direct Run": {
			arrange: func(t *testing.T, repo string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: ready})
				writeLog(t, repo, 42, t0, preflightOK, attemptStarts(42))
				holdLock(t, repo, 42)
			},
			issue: "en curso",
			want:  map[string]ticketRow{"42": {status: "en curso", activeRole: "Implementer"}},
		},
		"a Direct Run whose review runs after its commit": {
			arrange: func(t *testing.T, repo string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: ready})
				commitOnRunBranch(t, repo, "refs/heads/"+workspace.RunBranch(42), "Refs #42: el issue", "42")
				writeLog(t, repo, 42, t0, preflightOK, attemptStarts(42), attemptEnds(42, "ok"), reviewStarts)
				holdLock(t, repo, 42)
			},
			issue: "en curso",
			want:  map[string]ticketRow{"42": {status: "en curso", activeRole: "Reviewer"}},
		},
		"a Direct Run interrupted after its commit": {
			arrange: func(t *testing.T, repo string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: ready})
				commitOnRunBranch(t, repo, "refs/heads/"+workspace.RunBranch(42), "Refs #42: el issue", "42")
				writeLog(t, repo, 42, t0, preflightOK, attemptStarts(42), attemptEnds(42, "ok"), reviewStarts)
			},
			issue: "interrumpido",
			want:  map[string]ticketRow{"42": {status: "frenado"}},
		},
		"a Direct Run stopped in the review after its commit": {
			arrange: func(t *testing.T, repo string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: ready})
				commitOnRunBranch(t, repo, "refs/heads/"+workspace.RunBranch(42), "Refs #42: el issue", "42")
				writeLog(t, repo, 42, t0, preflightOK, attemptStarts(42), attemptEnds(42, "ok"), reviewStarts, stopped)
			},
			issue: "frenado",
			want:  map[string]ticketRow{"42": {status: "frenado"}},
		},
		"a Direct Run in needs-info": {
			arrange: func(t *testing.T, repo string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: []string{"needs-info"}})
				writeLog(t, repo, 42, t0, preflightOK, attemptStarts(42), attemptEnds(42, "ok"), stopped)
			},
			issue: "necesita respuesta",
			want:  map[string]ticketRow{"42": {status: "necesita respuesta"}},
		},
		"a Direct Run stopped by the Gate": {
			arrange: func(t *testing.T, repo string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: ready})
				writeLog(t, repo, 42, t0, preflightOK, attemptStarts(42), gateStarts(42), gateEnds(42), attemptEnds(42, "failed"), stopped)
			},
			issue: "frenado",
			want:  map[string]ticketRow{"42": {status: "frenado"}},
		},
		"a finished Direct Run": {
			arrange: func(t *testing.T, repo string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: ready})
				commitOnRunBranch(t, repo, "refs/heads/"+workspace.RunBranch(42), "Refs #42: el issue", "42")
				writeLog(t, repo, 42, t0, preflightOK, attemptStarts(42), attemptEnds(42, "ok"), prReady)
			},
			issue: "PR listo",
			want:  map[string]ticketRow{"42": {status: "integrado"}},
		},
		"an old folder without log": {
			arrange: func(t *testing.T, repo string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: ready})
				writeAudit(t, repo, 42, inAttempt(t, implementation(1, 0), workspace.BriefFile), "el Brief")
			},
			issue: "listo",
			want:  map[string]ticketRow{"42": {status: "listo"}},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			writeConfig(t, repo, validConfig)
			gh := newFakeGitHub()
			tt.arrange(t, repo, gh)
			srv := newServerWith(t, repo, gh)

			status, body := get(t, srv, "/issues/42", nil)

			require.Equal(t, http.StatusOK, status)
			require.Equal(t, tt.issue, issueStatus(t, body), "the status of the issue")
			require.Equal(t, tt.want, tickets(t, body))
		})
	}
}

func TestHandler_ShowsTheCommitsTheDependenciesAndTheLogOfTheDetail(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	writeConfig(t, repo, validConfig)
	gh := newFakeGitHub()
	breakdown(t, repo, gh)
	writeLog(t, repo, 42, t0, halfDone...)
	holdLock(t, repo, 42)
	srv := newServerWith(t, repo, gh)

	_, body := get(t, srv, "/issues/42", nil)

	require.Contains(t, body, "Refs #11: el núcleo")
	require.NotContains(t, body, "Refs #12: la lista", "a commit of another Run is not of this one")
	require.Contains(t, body, ">detail<", "the local id of the ticket")
	require.Contains(t, body, `<a href="https://github.com/acme/app/issues/12">#12</a>`)
	require.Contains(t, body, "#13", "the dependencies of a ticket")
	require.Contains(t, body, "bloqueo: tomado por un Driver vivo")
	require.Contains(t, body, "empieza el Gate", "the log of the last start")
	_, fragment := get(t, srv, "/issues/42/detail", nil)
	require.Equal(t, tickets(t, body), tickets(t, fragment), "the fragment the page rereads shows the same")
}

func TestHandler_TheListLinksTheDetailOfEveryIssue(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	writeLog(t, repo, 42, t0, preflightOK, stopped)
	srv := newServer(t, repo)

	_, body := get(t, srv, "/", nil)

	require.Contains(t, body, `<a href="/issues/42?worktree=`)
}

func TestHandler_RejectsADetailWithoutAnIssue(t *testing.T) {
	t.Parallel()
	srv := newServer(t, newRepo(t))

	for _, path := range []string{"/issues/x", "/issues/0", "/issues/-1", "/issues/042"} {
		status, _ := get(t, srv, path, nil)
		require.Equal(t, http.StatusNotFound, status, path)
	}
}

// nextStep is what the detail page shows as the next step: its text, with
// the code between backticks as the section «Resume» writes it, its commands and its
// links. Empty if it shows none.
type nextStep struct {
	text     string
	commands []string
	links    []string
}

func nextOf(t *testing.T, body string) nextStep {
	t.Helper()
	var got nextStep
	if m := regexp.MustCompile(`(?s)<p class="next-text">(.*?)</p>`).FindStringSubmatch(body); m != nil {
		text := strings.NewReplacer("<code>", "`", "</code>", "`").Replace(m[1])
		got.text = html.UnescapeString(text)
	}
	for _, m := range regexp.MustCompile(`data-copy="([^"]*)"`).FindAllStringSubmatch(body, -1) {
		got.commands = append(got.commands, html.UnescapeString(m[1]))
	}
	for _, m := range regexp.MustCompile(`<p class="link"><a href="([^"]*)">`).FindAllStringSubmatch(body, -1) {
		got.links = append(got.links, html.UnescapeString(m[1]))
	}
	return got
}

// resumeSection is the section «Resume» of the reference of the factory,
// without its subsections, its links and the bold of its terms.
func resumeSection(t *testing.T) string {
	t.Helper()
	doc, err := os.ReadFile("../docs/referencia/resume.md")
	require.NoError(t, err)
	section, ok := strings.CutPrefix(string(doc), "# Resume\n")
	require.True(t, ok, "docs/referencia/resume.md starts with the section «Resume»")
	section, _, _ = strings.Cut(section, "\n## ")
	section = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`).ReplaceAllString(section, "$1")
	return strings.ReplaceAll(section, "**", "")
}

// The exits of the Driver that stop the Run of issue 42 for a cause with a
// next step of its own, with the messages the Driver writes.
var (
	runtimeStop = errorLine("el Run del issue #42 frenó: Stage implementation, Attempt 1: falla `runtime`, que otro Attempt repetiría: " +
		"el runtime claude no existe. Qué hacer: revisá la config del Driver y volvé a correr `make factory ISSUE=42` para retomar el Run")
	publicationStop = errorLine("el Run del issue #42 frenó: Stage publication: no se pudo crear el sub-issue del ticket \"list\": gh: no hay conexión. " +
		"Qué hacer: volvé a correr `make factory ISSUE=42`: el Resume completa la publicación sin duplicar sub-issues")
)

// pendingStop is the exit of the Driver that stops the Run of issue 42
// because no ticket left can run, for the reasons why.
func pendingStop(why string) line {
	return errorLine("el Run del issue #42 frenó: Stage implementation: quedan tickets sin hacer y ninguno puede correr: " + why +
		"; el PR queda en draft y el review no corre. Qué hacer: corré `make factory ISSUE=42` para retomar el Run")
}

func TestHandler_GivesTheNextStepOfEveryCauseOfAStop(t *testing.T) {
	t.Parallel()

	contract := errorLine("el Run del issue #42 frenó: preflight: la base origin/trunk no cumple el contrato del cliente: falta 1 requisito. " +
		"Los Atomic Agents leen la base, no tu checkout: arreglá la base y volvé a correr. `make factory-doctor` comprueba tu checkout antes de commitear.")
	tests := map[string]struct {
		// arrange arranges the Run of issue 42 in the worktree other of the
		// repo, the one the Dashboard does not run on.
		arrange func(t *testing.T, other string, gh *fakeGitHub)
		text    string
		// commands are the commands, with {wt} for the worktree other.
		commands []string
		links    []string
	}{
		"a Direct Run that needs an answer": {
			arrange: func(t *testing.T, other string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: []string{"needs-info"}})
				writeLog(t, other, 42, t0, preflightOK, attemptStarts(42), attemptEnds(42, "ok"), stopped)
			},
			text:  "contestá la pregunta con un comentario en el issue, cambiá `needs-info` por `ready-for-agent` y volvé a correr el comando.",
			links: []string{"https://github.com/acme/app/issues/42"},
		},
		"a ticket that needs an answer": {
			arrange: func(t *testing.T, other string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: ready})
				gh.subIssues(42, sub(11, "core", ready), sub(12, "list", []string{"needs-info"}))
				writeLog(t, other, 42, t0, preflightOK, attemptStarts(12), attemptEnds(12, "ok"), stopped)
			},
			text: "contestá con un comentario las preguntas de cada sub-issue (si ya hay PR en draft, su sección «Preguntas abiertas» lista esos tickets), " +
				"volveles a poner `ready-for-agent` y volvé a correr el comando.",
			links: []string{"https://github.com/acme/app/issues/12"},
		},
		"a preflight that stopped because of the contract": {
			arrange: func(t *testing.T, other string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: ready})
				writeLog(t, other, 42, t0, contract)
			},
			text:     "corré `make factory-doctor`, arreglá lo que falte, llevalo a la base y volvé a correr el comando.",
			commands: []string{"make factory-doctor", "cd {wt} && make factory ISSUE=42"},
		},
		"a Run stopped by the Gate": {
			arrange: func(t *testing.T, other string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: ready})
				writeLog(t, other, 42, t0, preflightOK, attemptStarts(42), attemptEnds(42, "failed"), stopped)
			},
			text:     "revisá el worktree y la auditoría que dejó el Run, destrabá la causa y volvé a correr el comando.",
			commands: []string{"cd {wt} && make factory ISSUE=42"},
		},
		"a failure of the runtime that stops without retrying": {
			arrange: func(t *testing.T, other string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: ready})
				writeLog(t, other, 42, t0, preflightOK, attemptStarts(42), attemptEnds(42, "failed"), runtimeStop)
			},
			text: "corregí la config del Driver (`factory.json` en la raíz del repo cliente: ejecutable, modelo, effort) " +
				"o el adapter según el error del runtime que trae el mensaje y volvé a correr el comando.",
			commands: []string{"cd {wt} && make factory ISSUE=42"},
		},
		"a ticket without ready-for-agent": {
			arrange: func(t *testing.T, other string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: ready})
				gh.subIssues(42, sub(11, "core", ready), sub(12, "list", nil))
				writeLog(t, other, 42, t0, preflightOK, pendingStop("#12 (sin ready-for-agent)"))
			},
			text:     "poné la etiqueta o cerrá el bloqueante y volvé a correr el comando.",
			commands: []string{"cd {wt} && make factory ISSUE=42"},
		},
		"a ticket blocked by an issue outside the Run": {
			arrange: func(t *testing.T, other string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: ready})
				gh.issue(driver.Issue{Number: 500})
				gh.subIssues(42, sub(11, "core", ready, 500))
				writeLog(t, other, 42, t0, preflightOK, pendingStop("#11 (bloqueado por #500)"))
			},
			text:     "poné la etiqueta o cerrá el bloqueante y volvé a correr el comando.",
			commands: []string{"cd {wt} && make factory ISSUE=42"},
		},
		"a publication cut half way": {
			arrange: func(t *testing.T, other string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: ready})
				gh.subIssues(42, sub(11, "core", ready))
				writeAudit(t, other, 42, workspace.TicketsFile, "{}")
				writeLog(t, other, 42, t0, preflightOK, publicationStop)
			},
			text: "volvé a correr el comando desde el mismo checkout, con `tickets.json` en su lugar. " +
				"Si lo borraste, restauralo o volvé a correr `/to-tickets <n>` con los mismos `id`: " +
				"sin él, el Driver frena si ya hay sub-issues publicados, y si no llegó a crear ninguno corre el issue como Direct Run.",
			commands: []string{"cd {wt} && make factory ISSUE=42"},
		},
		"an interrupted Run": {
			arrange: func(t *testing.T, other string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: ready})
				writeLog(t, other, 42, t0, preflightOK, attemptStarts(42))
			},
			text:     "volvé a correr el comando en el worktree que muestra el Dashboard.",
			commands: []string{"cd {wt} && make factory ISSUE=42"},
		},
		"a pull request ready": {
			arrange: func(t *testing.T, other string, gh *fakeGitHub) {
				t.Helper()
				gh.issue(driver.Issue{Number: 42, Labels: ready})
				gh.pullRequest(workspace.RunBranch(42), "trunk", dashboard.PullRequest{URL: "https://github.com/acme/app/pull/7", State: dashboard.PullRequestOpen})
				writeLog(t, other, 42, t0, preflightOK, prReady)
			},
			text:  "revisá el PR en GitHub y mergealo.",
			links: []string{"https://github.com/acme/app/pull/7"},
		},
	}
	resume := resumeSection(t)
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			other := addWorktree(t, repo, "other")
			writeConfig(t, repo, validConfig)
			gh := newFakeGitHub()
			tt.arrange(t, other, gh)
			srv := newServerWith(t, repo, gh)

			_, body := get(t, srv, "/issues/42", nil)

			got := nextOf(t, body)
			require.Equal(t, tt.text, got.text)
			require.Contains(t, resume, got.text, "the text of the next step is the one of the section «Resume»")
			var commands []string
			for _, c := range tt.commands {
				commands = append(commands, strings.ReplaceAll(c, "{wt}", other))
			}
			require.Equal(t, commands, got.commands, "the command resumes from the worktree of the Run")
			require.Equal(t, tt.links, got.links)
		})
	}
}

func TestHandler_ShowsNoNextStepWhileTheRunRuns(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	writeConfig(t, repo, validConfig)
	gh := newFakeGitHub()
	gh.issue(driver.Issue{Number: 42, Labels: ready})
	writeLog(t, repo, 42, t0, preflightOK, attemptStarts(42))
	holdLock(t, repo, 42)
	srv := newServerWith(t, repo, gh)

	_, body := get(t, srv, "/issues/42", nil)

	require.Equal(t, nextStep{}, nextOf(t, body))
}

func TestHandler_ResumesFromTheChosenWorktree(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	other := addWorktree(t, repo, "other")
	writeLog(t, repo, 42, t0.Add(-1), preflightOK, stopped)
	writeLog(t, other, 42, t0, preflightOK, stopped)
	srv := newServer(t, repo)

	_, body := get(t, srv, "/issues/42", nil)
	require.Equal(t, []string{"cd " + other + " && make factory ISSUE=42"}, nextOf(t, body).commands, "the most recent worktree by default")

	_, body = get(t, srv, "/issues/42?worktree="+repo, nil)
	require.Equal(t, []string{"cd " + repo + " && make factory ISSUE=42"}, nextOf(t, body).commands)
}
