package driver

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ticketsSchema is the JSON Schema of the local Breakdown of an issue,
// .factory/issue-<n>/tickets.json, which /to-tickets writes.
//
//go:embed tickets.schema.json
var ticketsSchema []byte

// ticketMarker matches the marker the Driver leaves in the body of every
// ticket it publishes: <!-- factory:ticket <issue>/<id> -->.
var ticketMarker = regexp.MustCompile(`<!-- factory:ticket ([0-9]+)/([A-Za-z0-9][A-Za-z0-9._-]*) -->`)

// publishedMarker is the marker of the comment the Driver leaves on the issue
// once its Breakdown is published. From then on GitHub rules: the Driver
// never creates a ticket nor adds a dependency of the Breakdown again.
const publishedMarker = "<!-- factory:breakdown-published -->"

// ticket is a ticket of a local Breakdown.
type ticket struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	BlockedBy []string `json:"blocked_by"`
}

// breakdown is the Breakdown of a Run, as the preflight finds it: the
// tickets of the local Breakdown, if there is one, and the tickets already
// published as sub-issues of the issue.
type breakdown struct {
	// tickets are the tickets of tickets.json, in the order of the file; nil
	// if there is no local Breakdown.
	tickets []ticket
	// published are the sub-issues with the marker of the Driver, by the id
	// of their ticket.
	published map[string]SubIssue
	// unmarked are the numbers of the sub-issues without the marker of the
	// Driver. There are none until the Breakdown is published: after that,
	// GitHub rules and they are sub-issues whose marker was edited out.
	unmarked []int
	// done says whether the issue has the comment with publishedMarker: the
	// Breakdown is published and GitHub rules.
	done bool
}

// ticketsPath returns the path of the local Breakdown of issue.
func ticketsPath(repoDir string, issue int) string {
	return filepath.Join(repoDir, ".factory", fmt.Sprintf("issue-%d", issue), "tickets.json")
}

// ticketMarkerOf returns the marker of the ticket id of issue.
func ticketMarkerOf(issue int, id string) string {
	return fmt.Sprintf("<!-- factory:ticket %d/%s -->", issue, id)
}

// publishedTickets splits the sub-issues of issue into the ones with the
// marker of the Driver for issue, by the id of their ticket, and the numbers
// of the ones without it.
func publishedTickets(issue int, subs []SubIssue) (map[string]SubIssue, []int) {
	published := map[string]SubIssue{}
	var unmarked []int
	for _, s := range subs {
		m := ticketMarker.FindStringSubmatch(s.Body)
		if m == nil || m[1] != strconv.Itoa(issue) {
			unmarked = append(unmarked, s.Number)
			continue
		}
		if _, ok := published[m[2]]; !ok {
			published[m[2]] = s
		}
	}
	return published, unmarked
}

// loadTickets reads and validates the local Breakdown at path. It returns
// false if there is none.
func loadTickets(path string) ([]ticket, bool, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // the path of the local Breakdown is fixed by the Driver
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var file struct {
		Tickets []ticket `json:"tickets"`
	}
	if err := validateJSON(ticketsSchema, raw, "tickets.json", &file); err != nil {
		return nil, false, err
	}
	if err := checkTickets(file.Tickets); err != nil {
		return nil, false, err
	}
	return file.Tickets, true, nil
}

// checkTickets checks what the schema cannot: that the ids are unique, that
// every blocked_by names a ticket of the file and that the dependencies have
// no cycle.
func checkTickets(tickets []ticket) error {
	byID := make(map[string]ticket, len(tickets))
	for _, t := range tickets {
		if _, ok := byID[t.ID]; ok {
			return fmt.Errorf("tickets.json tiene el id %q repetido", t.ID)
		}
		byID[t.ID] = t
	}
	for _, t := range tickets {
		for _, b := range t.BlockedBy {
			if _, ok := byID[b]; !ok {
				return fmt.Errorf("tickets.json: el blocked_by del ticket %q apunta a %q, que no existe", t.ID, b)
			}
		}
	}

	const (
		unvisited = iota
		visiting
		visited
	)
	state := make(map[string]int, len(tickets))
	var path []string
	var visit func(id string) []string
	visit = func(id string) []string {
		switch state[id] {
		case visited:
			return nil
		case visiting:
			start := slices.Index(path, id)
			return append(slices.Clone(path[start:]), id)
		}
		state[id] = visiting
		path = append(path, id)
		for _, b := range byID[id].BlockedBy {
			if cycle := visit(b); cycle != nil {
				return cycle
			}
		}
		path = path[:len(path)-1]
		state[id] = visited
		return nil
	}
	for _, t := range tickets {
		if cycle := visit(t.ID); cycle != nil {
			quoted := make([]string, len(cycle))
			for i, id := range cycle {
				quoted[i] = strconv.Quote(id)
			}
			return fmt.Errorf("tickets.json tiene un ciclo de blocked_by: %s", strings.Join(quoted, " → "))
		}
	}
	return nil
}
