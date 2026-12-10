package dashboard

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/godoylucase/event-handlers/factory/driver"
)

// Timeline is the timeline of a Run: its Resumes, with their Attempts and the
// passes between agents, in order, and the time and the tokens of the Run.
type Timeline struct {
	Resumes []TimelineResume
	// Time is the time of the Run as the page shows it.
	Time string
	// Tokens are the tokens of the Run as the page shows them.
	Tokens string
}

// TimelineResume is a start of the Driver: the Resume Number, 0 the first.
type TimelineResume struct {
	Number int
	Steps  []TimelineStep
}

// TimelineStep is one row of the timeline: an Attempt, or a pass between
// agents that comes before the Attempt that receives it.
type TimelineStep struct {
	Attempt *TimelineAttempt
	Handoff *Handoff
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
	// Outcome is the outcome of the log or the Run Summary, "en curso" while
	// it runs, or unknown.
	Outcome string
	// Cause is why it failed; empty if it did not or it is unknown.
	Cause    string
	Duration string
	Tokens   string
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

// summaryData are the fields of the JSON of the Run Summary the timeline
// reads.
type summaryData struct {
	Attempts []struct {
		Stage   string `json:"stage"`
		Resume  int    `json:"resume"`
		Ticket  int    `json:"ticket"`
		Attempt int    `json:"attempt"`
		Role    string `json:"role"`
		Outcome string `json:"outcome"`
		Cause   string `json:"cause"`
	} `json:"attempts"`
	ReviewFindings []struct {
		Resume int `json:"resume"`
		findingData
	} `json:"review_findings"`
	Tokens           []driver.TokenCounts `json:"tokens"`
	WallClockSeconds *int64               `json:"wall_clock_seconds"`
}

// findingData is a Finding as the Report of the Reviewer and the Run Summary
// write it.
type findingData struct {
	Axis    string `json:"axis"`
	File    string `json:"file"`
	Line    *int   `json:"line"`
	Summary string `json:"summary"`
}

func (f findingData) finding() Finding {
	where := f.File
	if f.Line != nil {
		where += ":" + strconv.Itoa(*f.Line)
	}
	return Finding{Axis: f.Axis, Where: where, Summary: f.Summary}
}

// parseRunSummary reads the JSON embedded in body, the comment of the Run
// Summary; nil if it cannot.
func parseRunSummary(body string) *summaryData {
	_, rest, ok := strings.Cut(body, "```json\n")
	if !ok {
		return nil
	}
	block, _, ok := strings.Cut(rest, "\n```")
	if !ok {
		return nil
	}
	var s summaryData
	if json.Unmarshal([]byte(block), &s) != nil {
		return nil
	}
	return &s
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
}

// attemptFolder matches the folder of an Attempt under attempts/resume-<r>/,
// as the Driver names it.
//
// The folders of the Gates that run outside an Attempt are
// driver.MergeGateFolder and driver.PRGateFolder: their Attempt is 0, as in
// the lines of the log of those Gates.
var attemptFolder = regexp.MustCompile(`^(?:(implementation)|ticket-([0-9]+)(-integration)?|(review|pr)-(implementer|reviewer|pr_writer))-([0-9]+)$`)

// resumeFolder matches the folder of a Resume under attempts/.
var resumeFolder = regexp.MustCompile(`^resume-(0|[1-9][0-9]*)$`)

// buildTimeline is the timeline of the Run of issue, from its folder dir (empty
// if it has none), the lines of its log, the Run Summary (nil if unknown),
// and whether its Driver is alive.
func buildTimeline(dir string, issue int, lines []logLine, summary *summaryData, alive bool) Timeline {
	rows := map[attemptKey]*attemptRow{}
	row := func(k attemptKey) *attemptRow {
		r, ok := rows[k]
		if !ok {
			r = &attemptRow{key: k, first: -1}
			rows[k] = r
		}
		return r
	}
	if dir != "" {
		readAttemptFolders(filepath.Join(dir, driver.AttemptsDir), issue, row)
	}
	for i, l := range lines {
		gate := l.msg == driver.MsgGateStarts || l.msg == driver.MsgGateEnds
		if !gate && l.msg != driver.MsgAttemptStarts && l.msg != driver.MsgAttemptEnds {
			continue
		}
		k, ok := keyOf(l.attrs)
		// The Gate of an Attempt is part of its row; only a Gate outside an
		// Attempt, whose Attempt is 0, has its own.
		if !ok || gate != (k.attempt == 0) {
			continue
		}
		r := row(k)
		if r.first < 0 {
			r.first = i
		}
		if l.msg == driver.MsgAttemptStarts || l.msg == driver.MsgGateStarts {
			r.started = l.time
			continue
		}
		r.ended, r.hasEnd = l.time, true
		// A Gate that failed says which target did, as its cause.
		r.outcome, r.cause, r.hasData = l.attrs["outcome"], cmp.Or(l.attrs["cause"], l.attrs["target"]), true
	}
	if summary != nil {
		for _, a := range summary.Attempts {
			ticket := cmp.Or(a.Ticket, issue)
			r, ok := rows[attemptKey{resume: a.Resume, stage: a.Stage, role: a.Role, ticket: ticket, attempt: a.Attempt}]
			if ok && !r.hasData {
				r.outcome, r.cause, r.hasData = a.Outcome, a.Cause, true
			}
		}
	}

	byResume := map[int][]*attemptRow{}
	for _, r := range rows {
		byResume[r.key.resume] = append(byResume[r.key.resume], r)
	}
	t := Timeline{Time: runTime(lines, summary), Tokens: runTokens(rows, summary, alive)}
	for _, n := range slices.Sorted(maps.Keys(byResume)) {
		attempts := byResume[n]
		slices.SortFunc(attempts, compareRows)
		t.Resumes = append(t.Resumes, TimelineResume{Number: n, Steps: steps(attempts, summary, alive)})
	}
	return t
}

// readAttemptFolders adds to row the Attempts of the folders of every Resume
// under attempts. What it cannot read it skips.
func readAttemptFolders(attempts string, issue int, row func(attemptKey) *attemptRow) {
	resumes, err := os.ReadDir(attempts)
	if err != nil {
		return
	}
	for _, re := range resumes {
		m := resumeFolder.FindStringSubmatch(re.Name())
		if m == nil || !re.IsDir() {
			continue
		}
		resume, err := strconv.Atoi(m[1])
		if err != nil {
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

// mergeGateFolder matches driver.MergeGateFolder.
var mergeGateFolder = regexp.MustCompile(`^ticket-([0-9]+)-merge$`)

// folderKey is the Attempt of the folder name, without its Resume: a folder of
// a Gate outside an Attempt is its Attempt 0.
func folderKey(name string, issue int) (attemptKey, bool) {
	if name == driver.PRGateFolder {
		return attemptKey{ticket: issue, stage: string(driver.StagePR), role: string(driver.RolePRWriter)}, true
	}
	if m := mergeGateFolder.FindStringSubmatch(name); m != nil {
		t, err := strconv.Atoi(m[1])
		if err != nil || name != driver.MergeGateFolder(t) {
			return attemptKey{}, false
		}
		return attemptKey{ticket: t, stage: string(driver.StageIntegration), role: string(driver.RoleImplementer)}, true
	}
	m := attemptFolder.FindStringSubmatch(name)
	if m == nil {
		return attemptKey{}, false
	}
	n, err := strconv.Atoi(m[6])
	if err != nil {
		return attemptKey{}, false
	}
	k := attemptKey{ticket: issue, attempt: n, role: string(driver.RoleImplementer), stage: string(driver.StageImplementation)}
	switch {
	case m[2] != "":
		t, err := strconv.Atoi(m[2])
		if err != nil {
			return attemptKey{}, false
		}
		k.ticket = t
		if m[3] != "" {
			k.stage = string(driver.StageIntegration)
		}
	case m[4] != "":
		k.stage, k.role = m[4], m[5]
	}
	return k, true
}

// keyOf is the Attempt the attributes of a line of the log name.
func keyOf(attrs map[string]string) (attemptKey, bool) {
	var k attemptKey
	var err error
	k.stage, k.role = attrs["stage"], attrs["role"]
	if k.ticket, err = strconv.Atoi(attrs["ticket"]); err != nil {
		return attemptKey{}, false
	}
	if k.attempt, err = strconv.Atoi(attrs["attempt"]); err != nil {
		return attemptKey{}, false
	}
	if k.resume, err = strconv.Atoi(attrs["resume"]); err != nil {
		return attemptKey{}, false
	}
	return k, k.stage != "" && k.role != ""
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
func steps(attempts []*attemptRow, summary *summaryData, alive bool) []TimelineStep {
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
			out = append(out, TimelineStep{Attempt: timelineAttempt(r, alive)})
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
			out = append(out, TimelineStep{Handoff: h})
		}
		out = append(out, TimelineStep{Attempt: timelineAttempt(r, alive)})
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
	raw, err := os.ReadFile(filepath.Join(from.dir, driver.ReportFile))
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
	raw, err := os.ReadFile(filepath.Join(to.dir, driver.BriefFile))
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
func findingsHandoff(reviewer *attemptRow, summary *summaryData) *Handoff {
	h := &Handoff{
		Key:   fmt.Sprintf("findings-%d", reviewer.key.resume),
		From:  roleTitle(reviewer.key.role),
		To:    roleTitle(string(driver.RoleImplementer)),
		What:  unknown,
		Empty: "sin Findings",
	}
	found, ok := reportFindings(reviewer.dir)
	if !ok && summary != nil && summary.ReviewFindings != nil {
		found, ok = []Finding{}, true
		for _, f := range summary.ReviewFindings {
			if f.Resume == reviewer.key.resume {
				found = append(found, f.finding())
			}
		}
	}
	if ok {
		h.Findings = found
		h.What = fmt.Sprintf("%d Findings", len(found))
	}
	return h
}

// reportFindings are the Findings of the Report of the Reviewer in dir.
func reportFindings(dir string) ([]Finding, bool) {
	if dir == "" {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(dir, driver.ReportFile)) //nolint:gosec // a file of the .factory/ the Dashboard shows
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
func timelineAttempt(r *attemptRow, alive bool) *TimelineAttempt {
	a := &TimelineAttempt{
		Stage:    r.key.stage,
		Role:     roleTitle(r.key.role),
		Ticket:   r.key.ticket,
		Number:   r.key.attempt,
		Outcome:  unknown,
		Cause:    r.cause,
		Duration: unknown,
		Tokens:   attemptTokens(r.dir),
		Page:     r.page,
	}
	if r.key.attempt == 0 {
		a.Gate, a.Role, a.Tokens = true, "", ""
	}
	switch {
	case r.hasData:
		a.Outcome = r.outcome
	case alive && !r.started.IsZero():
		a.Outcome = "en curso"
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

// attemptTokens are the tokens of tokens.json in dir as the page shows them:
// unknown if it is missing, cannot be read or is null.
func attemptTokens(dir string) string {
	tokens := readTokens(dir)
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
	raw, err := os.ReadFile(filepath.Join(dir, driver.TokensFile)) //nolint:gosec // a file of the .factory/ the Dashboard shows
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
// one has them, followed by «hasta ahora» while one runs. Otherwise, as an
// old folder may not have them, they are the sum of the Run Summary. Either
// way, a count is unknown when some Attempt or Role does not know it.
func runTokens(rows map[attemptKey]*attemptRow, summary *summaryData, alive bool) string {
	sum := zeroTokens()
	complete, running := false, false
	for _, r := range rows {
		if r.key.attempt == 0 {
			continue
		}
		if alive && !r.hasEnd && !r.started.IsZero() {
			running = true
			continue
		}
		t := readTokens(r.dir)
		if t == nil {
			complete = false
			break
		}
		sum, complete = sum.Add(*t), true
	}
	switch {
	case complete && running:
		return showTokens(sum) + " hasta ahora"
	case complete:
		return showTokens(sum)
	}
	return summaryTokens(summary)
}

// summaryTokens are the tokens of the Run Summary, the sum of every Role:
// unknown without it or without Roles, and each count unknown when some Role
// has it in null.
func summaryTokens(summary *summaryData) string {
	if summary == nil || len(summary.Tokens) == 0 {
		return unknown
	}
	sum := zeroTokens()
	for _, t := range summary.Tokens {
		sum = sum.Add(t)
	}
	return showTokens(sum)
}

// runTime is the time of the Run: the wall clock of the Run Summary once
// its pull request is ready or, until then, from the first line of the log
// to the last one.
func runTime(lines []logLine, summary *summaryData) string {
	if summary != nil && summary.WallClockSeconds != nil {
		return formatDuration(time.Duration(*summary.WallClockSeconds) * time.Second)
	}
	if len(lines) == 0 {
		return unknown
	}
	return formatDuration(lines[len(lines)-1].time.Sub(lines[0].time)) + " hasta el último evento"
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
