package dashboard

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// Timeline is the timeline of a Run: its Resumes, with their Attempts and the
// passes between agents, in order, and the time and the tokens of the Run.
type Timeline struct {
	Resumes []TimelineResume
	// Time is the time of the Run as the page shows it.
	Time string
	// Tokens are the tokens of the Run, count by count.
	Tokens string
	// Summary are its tokens for a glance.
	Summary TokenSummary
	// Attempts counts its Attempts, and Failed the ones that ended without
	// ok.
	Attempts, Failed int
}

// TimelineResume is a start of the Driver: the Resume Number, 0 the first.
type TimelineResume struct {
	Number int
	Steps  []TimelineStep
	// Time is how long it took; empty if unknown.
	Time string
}

// HasCauses says whether some row of r has a cause to show.
func (r TimelineResume) HasCauses() bool {
	return slices.ContainsFunc(r.Steps, func(s TimelineStep) bool {
		return (s.Attempt != nil && s.Attempt.Cause != "") || (s.Operation != nil && s.Operation.Cause != "")
	})
}

// TimelineStep is one row of the timeline: an Attempt, a pass between agents
// that comes before the Attempt that receives it, or an Operation of the
// Driver, between the Attempts in the order of the log.
type TimelineStep struct {
	Attempt   *TimelineAttempt
	Handoff   *Handoff
	Operation *TimelineOperation
	// at is the index in the log of the first line of the Attempt of the row,
	// or of the one it passes to; -1 if it has none.
	at int
}

// TimelineOperation is one Operation of the Driver in the timeline.
type TimelineOperation struct {
	// Name is the name of the Operation as the page shows it.
	Name string
	// Stage and Ticket are the ones it runs in; empty and 0 if none, as the
	// preflight.
	Stage  string
	Ticket int
	// Outcome is its outcome in the log, running while it runs, or unknown.
	Outcome string
	// Cause is why it failed, as a merge with conflicts; empty if it did not
	// or it is unknown.
	Cause    string
	Duration string
	// Bar is its place in the time of its Resume; nil if unknown.
	Bar *Bar
	span
}

// TimelineAttempt is one Attempt of the timeline, or a Gate that runs
// outside an Attempt. What it cannot read is unknown.
type TimelineAttempt struct {
	// Gate says that it is a Gate that runs outside an Attempt, the one after
	// the merge of a ticket or the final one: it has no Role, no Number and no
	// tokens.
	Gate  bool
	Stage string
	// Role is the Role of its Atomic Agent as the glossary writes it.
	Role   string
	Ticket int
	Number int
	// Outcome is the outcome of the log or the Run Summary, running while it
	// runs, or unknown.
	Outcome string
	// Cause is why it failed; empty if it did not or it is unknown.
	Cause    string
	Duration string
	// Bar is its place in the time of its Resume; nil if unknown.
	Bar *Bar
	span
	// Tokens are its tokens, count by count, and Summary the same for a
	// glance; both empty for a Gate.
	Tokens  string
	Summary TokenSummary
	// Turns are its turns as the page shows them; empty for a Gate.
	Turns string
	// Page is the path of the page of the Attempt, with its Brief, its
	// Report, its Gate and its transcript; empty if it has no folder.
	Page string
}

// Handoff is a pass between agents: what the Driver gave the Atomic Agent of
// To, in its Brief, from what the one of From returned. There are four: the
// Findings of the Reviewer to the Implementer that corrects them, the Report
// of an Attempt that failed to the next Attempt, the Report of the
// implementation of a ticket to the Implementer of its integration, and the
// Behavior Changes of the commits of the Run to the PR Writer.
type Handoff struct {
	// Key names the pass across the refreshes of the page.
	Key  string
	From string
	To   string
	// What says what passed, for example «2 Findings».
	What string
	// Findings are the Findings of the Reviewer the pass carries.
	Findings []Finding
	// Report is the Report the pass carries, field by field.
	Report []ReportField
	// ReportRaw is the Report the pass carries as it is, when it is not JSON.
	ReportRaw string
	// Changes are the Behavior Changes the pass carries.
	Changes []string
	// Empty is what the page says when the pass carries nothing it can show.
	Empty string
}

// Finding is a Finding of the Reviewer as the timeline shows it.
type Finding struct {
	Axis    string
	Where   string
	Summary string
}

// findingData is a Finding as the Report of the Reviewer writes it.
type findingData struct {
	Axis    string `json:"axis"`
	File    string `json:"file"`
	Line    *int   `json:"line"`
	Summary string `json:"summary"`
}

func (f findingData) finding() Finding {
	return newFinding(f.Axis, f.File, f.Line, f.Summary)
}

// newFinding is the Finding of axis in file, at line if known, with summary.
func newFinding(axis, file string, line *int, summary string) Finding {
	where := file
	if line != nil {
		where += ":" + strconv.Itoa(*line)
	}
	return Finding{Axis: axis, Where: where, Summary: summary}
}

// attemptKey names an Attempt of a Run.
type attemptKey struct {
	resume  int
	stage   string
	role    string
	ticket  int
	attempt int
}

// attemptRow is what the timeline gathers of one Attempt.
type attemptRow struct {
	key attemptKey
	// dir is its folder; empty if it has none.
	dir string
	// page is the path of its page on the Dashboard; empty if it has no
	// folder.
	page string
	// first is the index of its first line in the log; -1 if it has none.
	first           int
	started, ended  time.Time
	outcome, cause  string
	hasEnd, hasData bool
	// tokens are the ones of its tokens.json, read once; nil if it is
	// missing, cannot be read or is null.
	tokens *driver.TokenCounts
	// running says that it is in course: it started and did not end while its
	// Driver is alive. The timeline decides it only here.
	running bool
	// live are the input tokens of its transcript while it runs without
	// tokens.json; nil otherwise, or if the transcript cannot be read.
	live *driver.TokenCounts
	// turns are its turns, from its transcript; nil if it cannot read them.
	turns *int
}

// isRunning says whether r is in course while its Driver is alive or not: it
// started and did not end.
func (r *attemptRow) isRunning(alive bool) bool {
	return alive && !r.hasEnd && !r.started.IsZero()
}

// readMetrics reads the tokens and the turns of r, an Attempt, once: its
// tokens.json and, while it runs, its transcript, or the result event of its
// transcript once it ended.
func (r *attemptRow) readMetrics() {
	r.tokens = readTokens(r.dir)
	if r.dir == "" {
		return
	}
	transcript := filepath.Join(r.dir, workspace.TranscriptFile)
	if !r.running {
		if n, ok := resultTurns(transcript); ok {
			r.turns = &n
		}
		return
	}
	m, ok := readLiveMetrics(transcript)
	if !ok {
		return
	}
	r.turns = &m.turns
	if r.tokens == nil {
		r.live = &m.tokens
	}
}

// shownTokens are the tokens of r as the page shows them: the ones of its
// tokens.json or, while it runs without one, the input of its transcript;
// nil if it has neither.
func (r *attemptRow) shownTokens() *driver.TokenCounts {
	if r.tokens != nil {
		return r.tokens
	}
	return r.live
}

// buildTimeline is the timeline of the Run of issue, from the folder of its
// Resumes attempts (empty if it has none), the lines of its log, the Run
// Summary (nil if unknown), and whether its Driver is alive.
func buildTimeline(attempts string, issue int, lines []logLine, summary *driver.RunSummary, alive bool) Timeline {
	rows := map[attemptKey]*attemptRow{}
	row := func(k attemptKey) *attemptRow {
		r, ok := rows[k]
		if !ok {
			r = &attemptRow{key: k, first: -1}
			rows[k] = r
		}
		return r
	}
	if attempts != "" {
		readAttemptFolders(attempts, issue, row)
	}
	ops := readOperations(lines)
	for i, l := range lines {
		gate := l.Msg == driver.MsgGateStarts || l.Msg == driver.MsgGateEnds
		if !gate && l.Msg != driver.MsgAttemptStarts && l.Msg != driver.MsgAttemptEnds {
			continue
		}
		k, ok := keyOf(l)
		// The Gate of an Attempt is part of its row; only a Gate outside an
		// Attempt, whose Attempt is 0, has its own.
		if !ok || gate != (k.attempt == 0) {
			continue
		}
		r := row(k)
		if r.first < 0 {
			r.first = i
		}
		if l.Msg == driver.MsgAttemptStarts || l.Msg == driver.MsgGateStarts {
			r.started = l.Time
			continue
		}
		r.ended, r.hasEnd = l.Time, true
		// A Gate that failed says which target did, as its cause.
		r.outcome, r.cause, r.hasData = string(l.Outcome), cmp.Or(string(l.Cause), l.Target), true
	}
	if summary != nil {
		for _, a := range summary.Attempts {
			ticket := cmp.Or(a.Ticket, issue)
			r, ok := rows[attemptKey{resume: a.Resume, stage: string(a.Stage), role: string(a.Role), ticket: ticket, attempt: a.Attempt}]
			if ok && !r.hasData {
				r.outcome, r.cause, r.hasData = string(a.Outcome), string(a.Cause), true
			}
		}
	}

	byResume := map[int][]*attemptRow{}
	for _, r := range rows {
		r.running = r.isRunning(alive)
		if r.key.attempt != 0 {
			r.readMetrics()
		}
		byResume[r.key.resume] = append(byResume[r.key.resume], r)
	}
	opsByResume := map[int][]*operationRow{}
	for _, o := range ops {
		opsByResume[o.key.resume] = append(opsByResume[o.key.resume], o)
	}
	resumes := slices.Sorted(maps.Keys(byResume))
	for n := range opsByResume {
		if _, ok := byResume[n]; !ok {
			resumes = append(resumes, n)
		}
	}
	slices.Sort(resumes)
	t := Timeline{Time: runTime(lines, summary)}
	t.Tokens, t.Summary = runTokens(rows, summary)
	for k, r := range rows {
		if k.attempt == 0 {
			continue
		}
		t.Attempts++
		if r.hasData && r.outcome != string(driver.OutcomeOK) {
			t.Failed++
		}
	}
	now := time.Now()
	for _, n := range resumes {
		attempts := byResume[n]
		slices.SortFunc(attempts, compareRows)
		resume := TimelineResume{
			Number: n,
			Steps:  withOperations(steps(attempts, summary), opsByResume[n], alive),
		}
		resume.layOut(now)
		t.Resumes = append(t.Resumes, resume)
	}
	return t
}

// operationKey names an Operation of the Driver, and pairs its end line with
// its start.
type operationKey struct {
	op     driver.Operation
	stage  string
	ticket int
	resume int
}

// operationRow is what the timeline gathers of one Operation of the Driver.
type operationRow struct {
	key operationKey
	// first is the index of its start line in the log.
	first          int
	started, ended time.Time
	hasEnd         bool
	outcome        driver.Outcome
	cause          driver.FailureCause
	durationMS     *int64
}

// readOperations are the Operations of lines, in the order they started,
// each with its end if the log has it. An Operation without its Resume, the
// ones of the preflight, which runs before the Driver knows it, is of the
// Resume of its start of the Driver.
func readOperations(lines []logLine) []*operationRow {
	resumes := startResumes(lines)
	var ops []*operationRow
	open := map[operationKey][]*operationRow{}
	for i, l := range lines {
		if l.Operation == "" || (l.Msg != driver.MsgOperationStarts && l.Msg != driver.MsgOperationEnds) {
			continue
		}
		k := operationKey{op: l.Operation, stage: string(l.Stage), resume: resumes[i]}
		if l.Ticket != nil {
			k.ticket = *l.Ticket
		}
		if l.Resume != nil {
			k.resume = *l.Resume
		}
		if l.Msg == driver.MsgOperationStarts {
			o := &operationRow{key: k, first: i, started: l.Time}
			ops = append(ops, o)
			open[k] = append(open[k], o)
			continue
		}
		pending := open[k]
		if len(pending) == 0 {
			continue
		}
		o := pending[0]
		open[k] = pending[1:]
		o.ended, o.hasEnd, o.outcome, o.cause, o.durationMS = l.Time, true, l.Outcome, l.Cause, l.DurationMS
	}
	return ops
}

// startResumes is the Resume of the start of the Driver of every line of
// lines: the one its lines name or, if none does, the one after the previous
// start. Only the Operations of the preflight need it: every other line
// that the timeline reads names its Resume.
func startResumes(lines []logLine) []int {
	out := make([]int, len(lines))
	next := 0
	for start := 0; start < len(lines); {
		end := start
		for end < len(lines)-1 && !isExit(lines[end]) {
			end++
		}
		resume := next
		for _, l := range lines[start : end+1] {
			if l.Resume != nil {
				resume = *l.Resume
				break
			}
		}
		for i := start; i <= end; i++ {
			out[i] = resume
		}
		next, start = resume+1, end+1
	}
	return out
}

// withOperations puts ops, the Operations of a Resume in the order they
// started, between steps, its Attempts, in the order of the log: an
// Operation goes before the first row that started after it, and the ones
// after every row go last.
func withOperations(steps []TimelineStep, ops []*operationRow, alive bool) []TimelineStep {
	out := make([]TimelineStep, 0, len(steps)+len(ops))
	i := 0
	for _, s := range steps {
		for s.at >= 0 && i < len(ops) && ops[i].first < s.at {
			out = append(out, TimelineStep{Operation: timelineOperation(ops[i], alive), at: ops[i].first})
			i++
		}
		out = append(out, s)
	}
	for ; i < len(ops); i++ {
		out = append(out, TimelineStep{Operation: timelineOperation(ops[i], alive), at: ops[i].first})
	}
	return out
}

// timelineOperation is o as the timeline shows it.
func timelineOperation(o *operationRow, alive bool) *TimelineOperation {
	k := o.key
	op := &TimelineOperation{Name: operationName(k.op), Stage: k.stage, Ticket: k.ticket, Outcome: unknown, Cause: string(o.cause), Duration: unknown}
	op.span = span{started: o.started, ended: o.ended, running: !o.hasEnd && alive}
	if k.stage == "" {
		op.Ticket = 0
	}
	switch {
	case o.hasEnd && o.outcome != "":
		op.Outcome = string(o.outcome)
	case !o.hasEnd && alive:
		op.Outcome = running
	}
	switch {
	case o.durationMS != nil:
		op.Duration = formatDuration(time.Duration(*o.durationMS) * time.Millisecond)
	case o.hasEnd:
		op.Duration = formatDuration(o.ended.Sub(o.started))
	}
	return op
}

// operationName is the name of an Operation of the Driver as the page shows
// it; an Operation it does not know shows as the log names it.
func operationName(op driver.Operation) string {
	switch op {
	case driver.OpPreflight:
		return "preflight"
	case driver.OpFetchBase:
		return "fetch de la base"
	case driver.OpCreateWorktree:
		return "crear un worktree"
	case driver.OpRemoveWorktree:
		return "borrar un worktree"
	case driver.OpMergeTicket:
		return "merge del ticket"
	case driver.OpPush:
		return "push"
	case driver.OpPublishTicket:
		return "publicar un ticket"
	case driver.OpPublishRunSummary:
		return "publicar el Run Summary"
	case driver.OpSyncPR:
		return "abrir o actualizar el PR"
	default:
		return string(op)
	}
}

// readAttemptFolders adds to row the Attempts of the folders of every Resume
// under attempts. What it cannot read it skips.
func readAttemptFolders(attempts string, issue int, row func(attemptKey) *attemptRow) {
	resumes, err := os.ReadDir(attempts)
	if err != nil {
		return
	}
	for _, re := range resumes {
		resume, ok := workspace.ResumeOf(re.Name())
		if !ok || !re.IsDir() {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(attempts, re.Name()))
		if err != nil {
			continue
		}
		for _, e := range entries {
			k, ok := folderKey(e.Name(), issue)
			if !ok || !e.IsDir() {
				continue
			}
			k.resume = resume
			r := row(k)
			r.dir = filepath.Join(attempts, re.Name(), e.Name())
			r.page = fmt.Sprintf("/issues/%d/attempts/%d/%s", issue, resume, e.Name())
		}
	}
}

// folderKey is the Attempt of the folder name of a Resume of the Run of
// issue, without its Resume: a folder of a Gate outside an Attempt is its
// Attempt 0, as in the lines of the log of those Gates.
func folderKey(name string, issue int) (attemptKey, bool) {
	a, ok := workspace.AttemptOf(name, issue)
	if !ok {
		return attemptKey{}, false
	}
	return attemptKey{stage: a.Stage, role: a.Role, ticket: a.Ticket, attempt: a.N}, true
}

// keyOf is the Attempt the attributes of a line of the log name.
func keyOf(l logLine) (attemptKey, bool) {
	if l.Ticket == nil || l.Attempt == nil || l.Resume == nil || l.Stage == "" || l.Role == "" {
		return attemptKey{}, false
	}
	return attemptKey{stage: string(l.Stage), role: string(l.Role), ticket: *l.Ticket, attempt: *l.Attempt, resume: *l.Resume}, true
}

// compareRows orders the Attempts of a Resume as they started in the log;
// the ones without lines go after, by Stage, ticket, Role and number.
func compareRows(a, b *attemptRow) int {
	if (a.first < 0) != (b.first < 0) {
		if a.first < 0 {
			return 1
		}
		return -1
	}
	return cmp.Or(
		cmp.Compare(a.first, b.first),
		cmp.Compare(stageRank(a.key.stage), stageRank(b.key.stage)),
		cmp.Compare(a.key.ticket, b.key.ticket),
		cmp.Compare(roleRank(a.key.role), roleRank(b.key.role)),
		cmp.Compare(a.key.attempt, b.key.attempt),
	)
}

func stageRank(s string) int {
	order := []driver.Stage{driver.StageImplementation, driver.StageIntegration, driver.StageReview, driver.StagePR}
	if i := slices.Index(order, driver.Stage(s)); i >= 0 {
		return i
	}
	return len(order)
}

func roleRank(r string) int {
	order := []driver.Role{driver.RoleReviewer, driver.RoleImplementer, driver.RolePRWriter}
	if i := slices.Index(order, driver.Role(r)); i >= 0 {
		return i
	}
	return len(order)
}

// steps are the rows of a Resume: its Attempts in order, each one after the
// pass between agents it receives, if any.
func steps(attempts []*attemptRow, summary *driver.RunSummary) []TimelineStep {
	byKey := make(map[attemptKey]*attemptRow, len(attempts))
	for _, r := range attempts {
		byKey[r.key] = r
	}
	var out []TimelineStep
	var reviewer *attemptRow
	// implemented are the last Attempts of the implementation of every
	// ticket, by ticket.
	implemented := map[int]*attemptRow{}
	for _, r := range attempts {
		k := r.key
		if k.attempt == 0 {
			// A Gate outside an Attempt receives nothing from an agent.
			out = append(out, TimelineStep{Attempt: timelineAttempt(r), at: r.first})
			continue
		}
		var h *Handoff
		switch {
		case k.stage == string(driver.StageReview) && k.role == string(driver.RoleReviewer):
			reviewer = r
		case k.stage == string(driver.StageReview) && k.role == string(driver.RoleImplementer) && k.attempt == 1 && reviewer != nil:
			h = findingsHandoff(reviewer, summary)
		}
		switch {
		case h != nil:
		case k.attempt > 1:
			previous := k
			previous.attempt--
			if from, ok := byKey[previous]; ok {
				h = retryHandoff(from, r)
			}
		case k.stage == string(driver.StageIntegration):
			h = integrationHandoff(implemented[k.ticket], r)
		case k.stage == string(driver.StagePR) && k.role == string(driver.RolePRWriter):
			h = changesHandoff(r)
		}
		if k.stage == string(driver.StageImplementation) {
			implemented[k.ticket] = r
		}
		if h != nil {
			out = append(out, TimelineStep{Handoff: h, at: r.first})
		}
		out = append(out, TimelineStep{Attempt: timelineAttempt(r), at: r.first})
	}
	return out
}

// passKey names the pass that to receives.
func passKey(kind string, to *attemptRow) string {
	k := to.key
	return fmt.Sprintf("%s-%d-%s-%s-%d-%d", kind, k.resume, k.stage, k.role, k.ticket, k.attempt)
}

// retryHandoff is the pass of the Report of from, an Attempt that failed, to
// to, the next Attempt of its Role; nil if from left no Report.
func retryHandoff(from, to *attemptRow) *Handoff {
	h := reportHandoff(from, to, passKey("retry", to))
	if h.What == unknown {
		return nil
	}
	return h
}

// integrationHandoff is the pass of the Report of the implementation of a
// ticket, its last Attempt from (nil if unknown), to to, the first Attempt
// of its integration.
func integrationHandoff(from, to *attemptRow) *Handoff {
	if from == nil {
		return &Handoff{
			Key: passKey("integration", to), From: roleTitle(string(driver.RoleImplementer)), To: roleTitle(to.key.role),
			What: unknown, Empty: unknown,
		}
	}
	return reportHandoff(from, to, passKey("integration", to))
}

// reportHandoff is the pass of the Report of from to to, named key: its What
// is unknown if the Report cannot be read.
func reportHandoff(from, to *attemptRow, key string) *Handoff {
	h := &Handoff{Key: key, From: roleTitle(from.key.role), To: roleTitle(to.key.role), What: unknown, Empty: unknown}
	if from.dir == "" {
		return h
	}
	raw, err := os.ReadFile(filepath.Join(from.dir, workspace.ReportFile))
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		return h
	}
	h.What = "Report"
	if fields, ok := reportFields(raw); ok {
		h.Report = fields
	} else {
		h.ReportRaw = string(raw)
	}
	return h
}

// changesHeading is the line of the Brief of the PR Writer after which the
// Driver lists the Behavior Changes of the commits of the Run, one per item,
// or «Ninguno.». It is a contract with the Brief of the PR Writer
// (roles/pr_writer/brief.md.tmpl): a change to it changes the Dashboard in
// the same PR.
const changesHeading = "Los trailers `Behavior-Change:` de los commits del **Run**"

// changesHandoff is the pass of the Behavior Changes of the commits of the
// Run to to, the first Attempt of the PR Writer, from its Brief. They come
// from the Reports of the Implementers.
func changesHandoff(to *attemptRow) *Handoff {
	h := &Handoff{
		Key: fmt.Sprintf("pr-%d", to.key.resume), From: roleTitle(string(driver.RoleImplementer)), To: roleTitle(to.key.role),
		What: unknown, Empty: unknown,
	}
	if to.dir == "" {
		return h
	}
	raw, err := os.ReadFile(filepath.Join(to.dir, workspace.BriefFile))
	if err != nil {
		return h
	}
	changes, ok := briefChanges(string(raw))
	if !ok {
		return h
	}
	h.Changes, h.Empty = changes, "sin Behavior Changes"
	h.What = fmt.Sprintf("%d Behavior Changes", len(changes))
	return h
}

// briefChanges are the Behavior Changes the Brief of the PR Writer lists
// after changesHeading; false if it has no such list.
func briefChanges(brief string) ([]string, bool) {
	_, rest, ok := strings.Cut(brief, changesHeading)
	if !ok {
		return nil, false
	}
	lines := strings.Split(rest, "\n")[1:]
	changes := []string{}
	for _, l := range lines {
		l = strings.TrimSpace(l)
		switch {
		case l == "" && len(changes) == 0:
		case strings.HasPrefix(l, "- "):
			changes = append(changes, strings.TrimPrefix(l, "- "))
		case l == "Ninguno." && len(changes) == 0:
			return changes, true
		default:
			return changes, len(changes) > 0
		}
	}
	return changes, len(changes) > 0
}

// findingsHandoff is the pass of the Findings of reviewer, the Attempt of the
// Reviewer, to the Implementer: from its Report or, if it cannot read it,
// from the Run Summary.
func findingsHandoff(reviewer *attemptRow, summary *driver.RunSummary) *Handoff {
	h := &Handoff{
		Key:   fmt.Sprintf("findings-%d", reviewer.key.resume),
		From:  roleTitle(reviewer.key.role),
		To:    roleTitle(string(driver.RoleImplementer)),
		What:  unknown,
		Empty: "sin Findings",
	}
	found, ok := reportFindings(reviewer.dir)
	if !ok {
		found, ok = summaryFindings(summary, reviewer.key.resume)
	}
	if ok {
		h.Findings = found
		h.What = fmt.Sprintf("%d Findings", len(found))
	}
	return h
}

// summaryFindings are the Findings of the review of the Resume resume in the
// Run Summary; false if unknown: without the Run Summary, or with one of a
// previous Driver, which did not record them.
func summaryFindings(summary *driver.RunSummary, resume int) ([]Finding, bool) {
	if summary == nil || summary.ReviewFindingsUnknown {
		return nil, false
	}
	found := []Finding{}
	for _, f := range summary.ReviewFindings {
		if f.Resume == resume {
			found = append(found, newFinding(f.Axis, f.File, f.Line, f.Summary))
		}
	}
	return found, true
}

// reportFindings are the Findings of the Report of the Reviewer in dir.
func reportFindings(dir string) ([]Finding, bool) {
	if dir == "" {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(dir, workspace.ReportFile)) //nolint:gosec // a file of the .factory/ the Dashboard shows
	if err != nil {
		return nil, false
	}
	var report struct {
		Findings []findingData `json:"findings"`
	}
	if json.Unmarshal(raw, &report) != nil || report.Findings == nil {
		return nil, false
	}
	found := make([]Finding, 0, len(report.Findings))
	for _, f := range report.Findings {
		found = append(found, f.finding())
	}
	return found, true
}

// timelineAttempt is r as the timeline shows it.
func timelineAttempt(r *attemptRow) *TimelineAttempt {
	a := &TimelineAttempt{
		Stage:    r.key.stage,
		Role:     roleTitle(r.key.role),
		Ticket:   r.key.ticket,
		Number:   r.key.attempt,
		Outcome:  unknown,
		Cause:    r.cause,
		Duration: unknown,
		Tokens:   attemptTokens(r.shownTokens()),
		Turns:    unknown,
		Page:     r.page,
		Summary:  TokenSummary{Input: unknown, Output: unknown},
		span:     span{started: r.started, ended: r.ended, running: r.running},
	}
	if t := r.shownTokens(); t != nil {
		a.Summary = summarize(*t)
	}
	if r.turns != nil {
		a.Turns = strconv.Itoa(*r.turns)
	}
	if r.key.attempt == 0 {
		a.Gate, a.Role, a.Tokens, a.Turns, a.Summary = true, "", "", "", TokenSummary{}
	}
	switch {
	case r.hasData:
		a.Outcome = r.outcome
	case r.running:
		a.Outcome = running
	}
	if r.hasEnd && !r.started.IsZero() {
		a.Duration = formatDuration(r.ended.Sub(r.started))
	}
	return a
}

// showTokens is t as the page shows it: uncached / cache write / cache read /
// output, with unknown for a count it does not know.
func showTokens(t driver.TokenCounts) string {
	counts := []*int{t.UncachedInput, t.CacheWrite, t.CacheRead, t.Output}
	shown := make([]string, len(counts))
	for i, n := range counts {
		shown[i] = unknown
		if n != nil {
			shown[i] = strconv.Itoa(*n)
		}
	}
	return strings.Join(shown, " / ")
}

// zeroTokens returns the counts with every count known and 0.
func zeroTokens() driver.TokenCounts {
	return driver.TokenCounts{UncachedInput: new(int), CacheWrite: new(int), CacheRead: new(int), Output: new(int)}
}

// attemptTokens are the tokens of an Attempt as the page shows them: unknown
// if they are nil.
func attemptTokens(tokens *driver.TokenCounts) string {
	if tokens == nil {
		return unknown
	}
	return showTokens(*tokens)
}

// readTokens are the tokens of tokens.json in dir; nil if it is missing,
// cannot be read or is null.
func readTokens(dir string) *driver.TokenCounts {
	if dir == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, workspace.TokensFile)) //nolint:gosec // a file of the .factory/ the Dashboard shows
	if err != nil {
		return nil
	}
	var tokens *driver.TokenCounts
	if json.Unmarshal(raw, &tokens) != nil {
		return nil
	}
	return tokens
}

// runTokens are the tokens of the Run. The Driver writes the tokens.json of
// an Attempt as it ends, and the Run Summary only as it leaves: so they are
// the sum of the tokens.json of every Attempt of rows that ended, if every
// one has them, and of the ones that run, followed by «hasta ahora». A
// running Attempt without tokens.json adds the input of its transcript and
// leaves the output unknown, as the stream does not report it whole until
// the end; without a transcript it can read, it leaves every count unknown,
// as its row does. Otherwise, as an old folder may not have them, they are
// the sum of the Run Summary. Either way, a count is unknown when some
// Attempt or Role does not know it. They come count by count and for a
// glance.
func runTokens(rows map[attemptKey]*attemptRow, summary *driver.RunSummary) (string, TokenSummary) {
	sum := zeroTokens()
	added, running := false, false
	for _, r := range rows {
		if r.key.attempt == 0 {
			continue
		}
		switch t := r.shownTokens(); {
		case r.running:
			// Without tokens.json nor a transcript it can read, every count
			// is unknown.
			var counts driver.TokenCounts
			if t != nil {
				counts = *t
			}
			sum = sum.Add(counts)
			running, added = true, true
		case t == nil:
			return summaryTokens(summary)
		default:
			sum, added = sum.Add(*t), true
		}
	}
	switch {
	case added && running:
		return showTokens(sum) + " hasta ahora", summarize(sum)
	case added:
		return showTokens(sum), summarize(sum)
	}
	return summaryTokens(summary)
}

// summaryTokens are the tokens of the Run Summary, the sum of every Role:
// unknown without it or without Roles, and each count unknown when some Role
// has it in null.
func summaryTokens(summary *driver.RunSummary) (string, TokenSummary) {
	if summary == nil || len(summary.Tokens) == 0 {
		return unknown, TokenSummary{Input: unknown, Output: unknown}
	}
	sum := zeroTokens()
	for _, t := range summary.Tokens {
		sum = sum.Add(t.TokenCounts)
	}
	return showTokens(sum), summarize(sum)
}

// runTime is the time of the Run: the wall clock of the Run Summary once
// its pull request is ready or, until then, from the first line of the log
// to the last one.
func runTime(lines []logLine, summary *driver.RunSummary) string {
	if summary != nil && summary.WallClockSeconds != nil {
		return formatDuration(time.Duration(*summary.WallClockSeconds) * time.Second)
	}
	if len(lines) == 0 {
		return unknown
	}
	return formatDuration(lines[len(lines)-1].Time.Sub(lines[0].Time)) + soFar
}

// soFar follows the time of a Run whose pull request is not ready yet.
const soFar = " hasta el último evento"

// ShortTime is the time of the Run without soFar, which SoFar says.
func (t Timeline) ShortTime() string {
	return strings.TrimSuffix(t.Time, soFar)
}

// SoFar says whether the time of the Run only counts up to its last event.
func (t Timeline) SoFar() bool {
	return strings.HasSuffix(t.Time, soFar)
}

// formatDuration writes d in seconds, minutes and hours.
func formatDuration(d time.Duration) string {
	s := int64(d.Round(time.Second) / time.Second)
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm %02ds", s/60, s%60)
	default:
		return fmt.Sprintf("%dh %02dm %02ds", s/3600, s%3600/60, s%60)
	}
}
