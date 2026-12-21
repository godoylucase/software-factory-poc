package dashboard

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// TicketStatus is the status of a ticket of a Run, computed with GitHub, git,
// the log and the lock.
type TicketStatus int

// The statuses of a ticket.
const (
	// TicketBlocked depends on another ticket that is not integrated.
	TicketBlocked TicketStatus = iota
	// TicketReady can start and no Attempt took it.
	TicketReady
	// TicketRunning has an Atomic Agent or the Gate working on it.
	TicketRunning
	// TicketAwaitingIntegration finished its implementation and waits its
	// turn to join the branch of the Run.
	TicketAwaitingIntegration
	// TicketNeedsInfo is in needs-info.
	TicketNeedsInfo
	// TicketStopped failed and the Run stopped, or the Run was interrupted.
	TicketStopped
	// TicketIntegrated has its commit on the branch of the Run.
	TicketIntegrated
)

// String is the text of the status, the one the page shows.
func (s TicketStatus) String() string {
	switch s {
	case TicketBlocked:
		return "bloqueado"
	case TicketReady:
		return "listo"
	case TicketRunning:
		return running
	case TicketAwaitingIntegration:
		return "esperando integración"
	case TicketNeedsInfo:
		return "necesita respuesta"
	case TicketStopped:
		return "frenado"
	case TicketIntegrated:
		return "integrado"
	default:
		return unknown
	}
}

// Ticket is a ticket of the Run of an issue. In a Direct Run, the issue is
// its own ticket.
type Ticket struct {
	Number int
	// ID is the local id of the ticket in the Breakdown, from the marker of
	// the Driver in its body; empty if it has none.
	ID string
	// URL is the issue of the ticket on GitHub; empty if unknown.
	URL       string
	BlockedBy []int
	Status    TicketStatus
	// ActiveRole says who works on a running ticket: the Role of its Atomic
	// Agent or the Gate. Empty otherwise.
	ActiveRole string
	// Commits are the commits Refs #<ticket> with Factory-Run: <issue> of the
	// branch of the Run, the newest first.
	Commits []Commit
}

// Commit is a commit of the Driver on the branch of the Run.
type Commit struct {
	SHA     string
	Subject string
}

// NextStep is what the HumanEngineer does to resume a Run that needs them.
// Its text is the one of the section «Resume» of docs/referencia/resume.md.
type NextStep struct {
	// Cause names why the Run needs the HumanEngineer.
	Cause string
	// Detail is why the Run stopped, as the Driver said it in the log; empty
	// if it did not stop.
	Detail string
	// Text is what to do, as the section «Resume» says it.
	Text string
	// Commands are the commands to copy, in order.
	Commands []string
	// Links are the pages of GitHub to open.
	Links []Link
}

// Link is a page of GitHub.
type Link struct {
	Text string
	URL  string
}

// The texts of the next steps, the same as the section «Resume» of
// docs/referencia/resume.md: a change of a cause changes both together.
const (
	nextNeedsInfoDirect    = "contestá la pregunta con un comentario en el issue, cambiá `needs-info` por `ready-for-agent` y volvé a correr el comando."
	nextNeedsInfoBreakdown = "contestá con un comentario las preguntas de cada sub-issue (si ya hay PR en draft, su sección «Preguntas abiertas» lista esos tickets), volveles a poner `ready-for-agent` y volvé a correr el comando."
	nextContract           = "corré `make factory-doctor`, arreglá lo que falte, llevalo a la base y volvé a correr el comando."
	nextRuntime            = "corregí la config del Driver (`factory.json` en la raíz del repo cliente: ejecutable, modelo, effort) o el adapter según el error del runtime que trae el mensaje y volvé a correr el comando."
	nextUnready            = "poné la etiqueta o cerrá el bloqueante y volvé a correr el comando."
	nextPublication        = "volvé a correr el comando desde el mismo checkout, con `tickets.json` en su lugar. Si lo borraste, restauralo o volvé a correr `/to-tickets <n>` con los mismos `id`: sin él, el Driver frena si ya hay sub-issues publicados, y si no llegó a crear ninguno corre el issue como Direct Run."
	nextStopped            = "revisá el worktree y la auditoría que dejó el Run, destrabá la causa y volvé a correr el comando."
	nextInterrupted        = "volvé a correr el comando en el worktree que muestra el Dashboard."
	nextPRReady            = "revisá el PR en GitHub y mergealo."
)

// detail is what the detail page of an issue shows.
type detail struct {
	Run Run
	// Title is the title of the issue, and URL its page on GitHub; empty if
	// unknown.
	Title, URL string
	// Phases are the steps of the Run to its merge; empty if unknown.
	Phases []Phase
	// Choices are the Runs of the issue in every worktree, the shown one
	// first.
	Choices []Run
	// Direct says that the issue is its own ticket.
	Direct bool
	// Tickets are the tickets of the Run; empty if unknown.
	Tickets []Ticket
	// TicketsUnknown says that the tickets cannot be known without GitHub.
	TicketsUnknown bool
	Next           *NextStep
	// Lock says whether a Driver holds the lock of the Run.
	Lock bool
	// Log are the lines of driver.log of the last start of the Run.
	Log []LogEntry
	// PR is the pull request of the Run; nil if unknown.
	PR *PullRequest
	// Timeline is the timeline of the Run, with the time and the tokens of
	// every Attempt and of the Run.
	Timeline Timeline
}

// LogEntry is a line of driver.log as the page shows it.
type LogEntry struct {
	Level string
	Msg   string
	Time  string
	// Detail says what the line is about; empty if it says nothing.
	Detail string
}

// issueData is what the Dashboard last read from GitHub of one issue.
type issueData struct {
	repo  string
	issue driver.Issue
	subs  []driver.SubIssue
	// outside are the states of the issues outside the Run that block a
	// ticket.
	outside map[int]string
	pr      PullRequest
	hasPR   bool
	// summary is the Run Summary of the issue; nil if it has none or it
	// cannot be read.
	summary *driver.RunSummary
}

// asList is what d says of issue as the list reads GitHub, so the status of
// its Run is the same in the list and in the detail.
func (d *issueData) asList(issue int) *githubData {
	list := newGitHubData()
	list.addTickets(issue, d.subs)
	if d.issue.State != driver.StateClosed {
		if slices.Contains(d.issue.Labels, needsInfoLabel) {
			list.needsInfo = []int{issue}
		}
		if slices.Contains(d.issue.Labels, readyLabel) {
			list.ready = []int{issue}
		}
	}
	if d.hasPR {
		list.prs[issue] = d.pr
	}
	return list
}

// fetchIssue reads from gh the issue, its sub-issues, the issues outside the
// Run that block them and the pull request of its Run.
func fetchIssue(ctx context.Context, gh GitHub, cfg driver.GitHubConfig, issue int) (*issueData, error) {
	data := &issueData{repo: cfg.Repo, outside: map[int]string{}}
	var (
		body       string
		hasSummary bool
	)
	err := parallel(ctx,
		func(ctx context.Context) (err error) {
			data.issue, err = gh.Issue(ctx, issue)
			return err
		},
		func(ctx context.Context) (err error) {
			data.subs, err = gh.SubIssues(ctx, issue)
			return err
		},
		func(ctx context.Context) (err error) {
			data.pr, data.hasPR, err = gh.PullRequest(ctx, workspace.RunBranch(issue), cfg.BaseBranch)
			return err
		},
		func(ctx context.Context) (err error) {
			body, hasSummary, err = gh.FindComment(ctx, issue, driver.SummaryMarker)
			return err
		},
	)
	if err != nil {
		return nil, err
	}
	if hasSummary {
		// A Run Summary the Driver cannot read shows as one the issue lacks.
		if s, err := driver.ParseRunSummary(body); err == nil {
			data.summary = &s
		}
	}
	var blockers []int
	for _, s := range data.subs {
		for _, b := range s.BlockedBy {
			if slices.Contains(blockers, b) || slices.ContainsFunc(data.subs, func(o driver.SubIssue) bool { return o.Number == b }) {
				continue
			}
			blockers = append(blockers, b)
		}
	}
	states := make([]string, len(blockers))
	tasks := make([]func(context.Context) error, len(blockers))
	for i, b := range blockers {
		tasks[i] = func(ctx context.Context) error {
			blocker, err := gh.Issue(ctx, b)
			states[i] = blocker.State
			return err
		}
	}
	if err := parallel(ctx, tasks...); err != nil {
		return nil, err
	}
	for i, b := range blockers {
		data.outside[b] = states[i]
	}
	return data, nil
}

// buildDetail is the detail of the issue of run, shown from the worktree of
// run, with what GitHub says of it, if data is not nil. choices are the Runs
// of the issue in every worktree.
func buildDetail(ctx context.Context, checkout string, run Run, choices []Run, data *issueData) detail {
	d := detail{Run: run, Choices: choices}
	var all, lines []logLine
	var attempts string
	if run.Worktree != "" {
		ws := workspace.ForIssue(run.Worktree, run.Issue)
		attempts = ws.AttemptsDir()
		all = readLog(ws.Log())
		lines = lastStart(all)
		d.Lock = lockHeld(ws.Lock())
		for _, l := range lines {
			d.Log = append(d.Log, LogEntry{Level: l.Level, Msg: l.Msg, Time: l.Time.Local().Format("15:04:05"), Detail: describe(l)})
		}
	}
	commits := runCommits(ctx, worktreeOf(run, checkout), baseRef(checkout), run.Issue)
	alive := run.Status == StatusRunning
	var summary *driver.RunSummary
	if data != nil {
		summary = data.summary
	}
	d.Timeline = buildTimeline(attempts, run.Issue, all, summary, alive)

	switch {
	case data != nil && len(data.subs) > 0:
		integrated := map[int]bool{}
		closed := map[int]bool{}
		for _, s := range data.subs {
			integrated[s.Number] = len(commits[s.Number]) > 0
			closed[s.Number] = s.State == driver.StateClosed
		}
		for n, state := range data.outside {
			closed[n] = state == driver.StateClosed
		}
		for _, s := range data.subs {
			t := Ticket{Number: s.Number, ID: ticketID(run.Issue, s.Body), URL: issueURL(data.repo, s.Number), BlockedBy: s.BlockedBy, Commits: commits[s.Number]}
			blocked := slices.ContainsFunc(s.BlockedBy, func(b int) bool { return !integrated[b] && !closed[b] })
			t.Status, t.ActiveRole = ticketStatus(ticketInput{
				integrated: integrated[s.Number],
				needsInfo:  slices.Contains(s.Labels, needsInfoLabel),
				alive:      alive,
				blocked:    blocked,
				events:     ticketEvents(lines, s.Number),
			})
			d.Tickets = append(d.Tickets, t)
		}
	case data == nil && hasBreakdown(run):
		d.TicketsUnknown = true
	default:
		d.Direct = true
		t := Ticket{Number: run.Issue, Commits: commits[run.Issue]}
		var needsInfo bool
		if data != nil {
			t.URL = issueURL(data.repo, run.Issue)
			needsInfo = slices.Contains(data.issue.Labels, needsInfoLabel)
		}
		stopped := run.Status == StatusStopped || run.Status == StatusInterrupted
		t.Status, t.ActiveRole = ticketStatus(ticketInput{
			// Its commit is there once the implementation ends, but the Run
			// still has the review and the pull request ahead: until it gets
			// there, the Run running or stopped says more.
			integrated: len(commits[run.Issue]) > 0 && !alive && !stopped,
			direct:     true,
			needsInfo:  needsInfo,
			alive:      alive,
			stopped:    stopped,
			events:     ticketEvents(lines, run.Issue),
		})
		d.Tickets = []Ticket{t}
	}
	if data != nil && data.hasPR {
		pr := data.pr
		d.PR = &pr
	}
	if data != nil {
		d.Title, d.URL = data.issue.Title, issueURL(data.repo, run.Issue)
	}
	d.Next = nextStep(d, lines, checkout)
	if d.Next != nil {
		d.Next.Detail = stopDetail(lines)
	}
	d.Phases = phases(d)
	return d
}

// worktreeOf is the worktree of run or, if it has no folder, the checkout.
func worktreeOf(run Run, checkout string) string {
	if run.Worktree != "" {
		return run.Worktree
	}
	return checkout
}

// hasBreakdown says whether the folder of run has a local Breakdown.
func hasBreakdown(run Run) bool {
	if run.Worktree == "" {
		return false
	}
	_, err := os.Stat(workspace.ForIssue(run.Worktree, run.Issue).Tickets())
	return err == nil
}

// ticketInput is what the status of a ticket is computed from.
type ticketInput struct {
	// integrated says that the branch of the Run has its commit.
	integrated bool
	// direct says that the ticket is the issue itself, which has no
	// integration to wait for.
	direct    bool
	needsInfo bool
	// alive says that a Driver holds the lock of the Run.
	alive bool
	// stopped says that the Run stopped or was interrupted, for a ticket
	// that is the issue itself.
	stopped bool
	// blocked says that a ticket it depends on is not integrated nor closed.
	blocked bool
	// events are the lines of the log of the last start about the ticket.
	events []logLine
}

// ticketStatus is the status of a ticket and, if running, who works on it.
func ticketStatus(in ticketInput) (TicketStatus, string) {
	role, open := openWork(in.events)
	switch {
	case in.integrated:
		return TicketIntegrated, ""
	case in.needsInfo:
		return TicketNeedsInfo, ""
	case in.alive && open:
		return TicketRunning, role
	case in.alive && !in.direct && implementationDone(in.events):
		return TicketAwaitingIntegration, ""
	case in.alive && len(in.events) > 0:
		return TicketRunning, role
	case !in.alive && (in.stopped || len(in.events) > 0):
		return TicketStopped, ""
	case in.blocked:
		return TicketBlocked, ""
	default:
		return TicketReady, ""
	}
}

// openWork says who works on a ticket after events: the Gate if a Gate
// started and did not end, or the Role of the last Attempt that started and
// did not end. role is the Role of the last Attempt even if nothing is open.
func openWork(events []logLine) (role string, open bool) {
	var attempt, gate bool
	for _, e := range events {
		switch e.Msg {
		case driver.MsgAttemptStarts:
			attempt, role = true, roleTitle(string(e.Role))
		case driver.MsgAttemptEnds:
			attempt = false
		case driver.MsgGateStarts:
			gate = true
		case driver.MsgGateEnds:
			gate = false
		}
	}
	if gate {
		return "Gate", true
	}
	return role, attempt
}

// implementationDone says whether the last Attempt of the implementation of a
// ticket in events ended ok: what is left is its integration.
func implementationDone(events []logLine) bool {
	done := false
	for _, e := range events {
		if e.Msg == driver.MsgAttemptEnds && e.Stage == driver.StageImplementation {
			done = e.Outcome == driver.OutcomeOK
		}
	}
	return done
}

// roleTitle is the name of a Role of the log as the glossary writes it.
func roleTitle(role string) string {
	switch role {
	case "implementer":
		return "Implementer"
	case "reviewer":
		return "Reviewer"
	case "pr_writer":
		return "PR Writer"
	case "":
		return "Atomic Agent"
	default:
		return role
	}
}

// ticketEvents are the lines of the Attempts and the Gates of ticket in
// lines.
func ticketEvents(lines []logLine, ticket int) []logLine {
	var out []logLine
	for _, l := range lines {
		switch l.Msg {
		case driver.MsgAttemptStarts, driver.MsgAttemptEnds, driver.MsgGateStarts, driver.MsgGateEnds:
			if l.Ticket != nil && *l.Ticket == ticket {
				out = append(out, l)
			}
		}
	}
	return out
}

// lastStart are the lines of the last start of the Driver in lines: the ones
// after the exit of the previous start.
func lastStart(lines []logLine) []logLine {
	start := 0
	for i := range len(lines) - 1 {
		if isExit(lines[i]) {
			start = i + 1
		}
	}
	return lines[start:]
}

// isExit says whether l is the last line of a start: a stop or the pull
// request ready.
func isExit(l logLine) bool {
	return statusOf(l) != StatusInterrupted
}

// stopCause is why the last start of a Run stopped, as far as the next step
// of the HumanEngineer changes with it.
type stopCause int

const (
	// stopOther is any cause without a next step of its own.
	stopOther stopCause = iota
	// stopContract is the preflight that stopped because the base does not
	// meet the contract of the client.
	stopContract
	// stopRuntime is a failure of the runtime that stops without retrying.
	stopRuntime
	// stopUnready is a ticket left without ready-for-agent, or blocked by an
	// issue outside the Run, when no ticket can run.
	stopUnready
	// stopPublication is a publication of the Breakdown cut half way.
	stopPublication
)

// causeOf is why the last start in lines stopped, from the message of its
// exit, the one the Driver writes for each cause.
func causeOf(lines []logLine) stopCause {
	if len(lines) == 0 {
		return stopOther
	}
	last := lines[len(lines)-1]
	if statusOf(last) != StatusStopped {
		return stopOther
	}
	switch msg := last.Msg; {
	case strings.Contains(msg, driver.MsgStopped+"preflight: ") && strings.Contains(msg, "no cumple el contrato del cliente"):
		return stopContract
	case strings.Contains(msg, driver.MsgStopped+"Stage "+string(driver.StagePublication)+": "):
		return stopPublication
	case strings.Contains(msg, "falla `runtime`, que otro Attempt repetiría"):
		return stopRuntime
	case strings.Contains(msg, "quedan tickets sin hacer y ninguno puede correr"):
		return stopUnready
	default:
		return stopOther
	}
}

// stopDetail is why the last start in lines stopped, as the Driver said it in
// its exit; empty if it did not stop.
func stopDetail(lines []logLine) string {
	if len(lines) == 0 {
		return ""
	}
	last := lines[len(lines)-1]
	if statusOf(last) != StatusStopped {
		return ""
	}
	_, detail, _ := strings.Cut(last.Msg, driver.MsgStopped)
	return detail
}

// nextStep is what the HumanEngineer does next with the Run of d, from the
// cause that stopped it; nil if the Run does not need them.
func nextStep(d detail, lines []logLine, checkout string) *NextStep {
	run := d.Run
	resume := resumeCommand(worktreeOf(run, checkout), run.Issue)
	var asking []Ticket
	for _, t := range d.Tickets {
		if t.Status == TicketNeedsInfo {
			asking = append(asking, t)
		}
	}
	switch {
	case run.Status == StatusRunning, run.Status == StatusMerged:
		return nil
	case run.Status == StatusPRReady:
		next := &NextStep{Cause: "PR listo para review", Text: nextPRReady}
		if d.PR != nil && d.PR.URL != "" {
			next.Links = []Link{{Text: "el PR del Run", URL: d.PR.URL}}
		}
		return next
	case len(asking) > 0 || run.Status == StatusNeedsInfo:
		next := &NextStep{Cause: "necesita respuesta", Text: nextNeedsInfoDirect}
		if !d.Direct {
			next.Text = nextNeedsInfoBreakdown
		}
		for _, t := range asking {
			if t.URL != "" {
				next.Links = append(next.Links, Link{Text: fmt.Sprintf("la pregunta de #%d", t.Number), URL: t.URL})
			}
		}
		return next
	case run.Status == StatusStopped:
		switch causeOf(lines) {
		case stopContract:
			return &NextStep{
				Cause:    "el preflight frenó porque la base no cumple el contrato del cliente",
				Text:     nextContract,
				Commands: []string{"make factory-doctor", resume},
			}
		case stopRuntime:
			return &NextStep{Cause: "una falla del runtime frenó sin reintentar", Text: nextRuntime, Commands: []string{resume}}
		case stopUnready:
			return &NextStep{Cause: "un ticket sin ready-for-agent o bloqueado por un issue de afuera del Run", Text: nextUnready, Commands: []string{resume}}
		case stopPublication:
			return &NextStep{Cause: "la publicación del Breakdown quedó cortada", Text: nextPublication, Commands: []string{resume}}
		default:
			return &NextStep{Cause: "frenado", Text: nextStopped, Commands: []string{resume}}
		}
	case run.Status == StatusInterrupted:
		return &NextStep{Cause: "interrumpido", Text: nextInterrupted, Commands: []string{resume}}
	default:
		return nil
	}
}

// resumeCommand is the command that resumes the Run of issue from worktree.
func resumeCommand(worktree string, issue int) string {
	return fmt.Sprintf("cd %s && make factory ISSUE=%d", shellQuote(worktree), issue)
}

// shellQuote quotes s for a POSIX shell, unless it only has characters that
// need no quotes.
func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/._-+:@,=") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ticketMarker matches the marker the Driver leaves at the end of the body of
// a ticket it published: <!-- factory:ticket <n>/<id> -->.
var ticketMarker = regexp.MustCompile(`<!-- factory:ticket ([0-9]+)/([A-Za-z0-9][A-Za-z0-9._-]*) -->`)

// ticketID is the local id of the ticket of issue whose body is body; empty
// if it has no marker of issue.
func ticketID(issue int, body string) string {
	for _, m := range ticketMarker.FindAllStringSubmatch(body, -1) {
		if m[1] == strconv.Itoa(issue) {
			return m[2]
		}
	}
	return ""
}

// issueURL is the page of issue on GitHub, in repo (owner/name).
func issueURL(repo string, issue int) string {
	if repo == "" {
		return ""
	}
	return fmt.Sprintf("https://github.com/%s/issues/%d", repo, issue)
}

// runCommits are the commits of the Run Ledger of the Run of issue, by the
// issue of their subject, the newest first, from base, the ref of the base
// branch. It reads the branch in the remote (origin/factory/issue-<n>), the
// one the Driver integrates into, or the local one if there is no remote. It
// is empty if git cannot read it.
func runCommits(ctx context.Context, repoDir, base string, issue int) map[int][]Commit {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	branch := workspace.RunBranch(issue)
	var ref string
	for _, r := range []string{"refs/remotes/origin/" + branch, "refs/heads/" + branch} {
		if exec.CommandContext(ctx, "git", "-C", repoDir, "rev-parse", "--verify", "--quiet", r).Run() == nil { //nolint:gosec // git on the repo the Dashboard shows
			ref = r
			break
		}
	}
	if ref == "" {
		return nil
	}
	ledger, err := driver.ReadLedger(ctx, repoDir, base, issue, ref)
	if err != nil {
		return nil
	}
	commits := map[int][]Commit{}
	for t, cs := range ledger.Commits {
		for _, c := range cs {
			commits[t] = append(commits[t], Commit{SHA: c.SHA, Subject: c.Subject})
		}
	}
	return commits
}

// baseRef is the ref of the base branch of the factory.json of checkout:
// origin/<base branch>. It is empty without a valid factory.json, and then
// the Dashboard reads the whole branch of the Run.
func baseRef(checkout string) string {
	cfg, err := driver.LoadConfig(filepath.Join(checkout, configFile))
	if err != nil {
		return ""
	}
	return "origin/" + cfg.GitHub.BaseBranch
}
