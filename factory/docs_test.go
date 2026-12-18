package factory_test

import (
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/require"
)

// docSizeLimit is the most bytes a document of the factory may weigh. An
// Atomic Agent that reads one pays for it in every turn that follows, so a
// document over the limit is split by topic, never given a higher limit.
const docSizeLimit = 16 * 1024

// markdownFiles are the .md under root, without walking the directories that
// skip reports.
func markdownFiles(t *testing.T, root string, skip func(path string, d fs.DirEntry) bool) []string {
	t.Helper()
	var docs []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && skip(path, d) {
			return filepath.SkipDir
		}
		if !d.IsDir() && filepath.Ext(path) == ".md" {
			docs = append(docs, path)
		}
		return nil
	})
	require.NoError(t, err)
	return docs
}

// sizedDocs are the documents under the limit: the ones at the root of the
// factory and every .md of docs/ except the ADRs, which record a decision and
// are not split.
func sizedDocs(t *testing.T) []string {
	t.Helper()
	inDocs := markdownFiles(t, "docs", func(path string, _ fs.DirEntry) bool {
		return path == filepath.Join("docs", "adr")
	})
	return append([]string{"README.md", "AGENTS.md", "GLOSSARY.md", "CODING_STANDARDS.md"}, inDocs...)
}

func TestDocs_FitInTheSizeLimit(t *testing.T) {
	t.Parallel()
	docs := sizedDocs(t)
	require.Contains(t, docs, filepath.Join("docs", "to-tickets.md"), "the walk reaches docs/")

	for _, doc := range docs {
		info, err := os.Stat(doc)
		require.NoError(t, err)
		require.LessOrEqualf(t, info.Size(), int64(docSizeLimit),
			"%s weighs %d bytes, over the limit of %d bytes: split it by topic, do not raise the limit",
			doc, info.Size(), docSizeLimit)
	}
}

func TestDocs_LeaveTheADRsOutOfTheSizeLimit(t *testing.T) {
	t.Parallel()

	for _, doc := range sizedDocs(t) {
		require.NotContains(t, doc, filepath.Join("docs", "adr"))
	}
}

// linkedDocs are the .md of the factory whose links are checked: all of them
// except the templates, which are written for the root of a client.
func linkedDocs(t *testing.T) []string {
	t.Helper()
	return markdownFiles(t, ".", func(path string, d fs.DirEntry) bool {
		return path != "." && (path == "templates" || path == "bin" || strings.HasPrefix(d.Name(), "."))
	})
}

func TestDocs_LinksPointToAnExistingTarget(t *testing.T) {
	t.Parallel()
	docs := linkedDocs(t)
	require.Contains(t, docs, filepath.Join("docs", "adr", "0002-factory-boundary.md"), "the ADRs are checked")

	for _, doc := range docs {
		data, err := os.ReadFile(doc) //nolint:gosec // the walk of factory/ chooses the path
		require.NoError(t, err)
		for _, link := range markdownLinks(string(data)) {
			if strings.Contains(link, "://") || strings.HasPrefix(link, "mailto:") {
				continue
			}
			rawPath, rawAnchor, _ := strings.Cut(link, "#")
			target := doc
			if rawPath != "" {
				p, err := url.PathUnescape(rawPath)
				require.NoError(t, err, "%s: link %s", doc, link)
				target = filepath.Join(filepath.Dir(doc), filepath.FromSlash(p))
			}
			require.Falsef(t, target == ".." || strings.HasPrefix(target, ".."+string(filepath.Separator)) || filepath.IsAbs(target),
				"%s: link %s leaves factory/", doc, link)
			info, err := os.Stat(target)
			require.NoErrorf(t, err, "%s: link %s points to a path that does not exist", doc, link)
			if rawAnchor == "" {
				continue
			}
			anchor, err := url.PathUnescape(rawAnchor)
			require.NoError(t, err, "%s: link %s", doc, link)
			require.Falsef(t, info.IsDir(), "%s: link %s has an anchor into a directory", doc, link)
			content, err := os.ReadFile(target) //nolint:gosec // a link that leaves factory/ already failed above
			require.NoError(t, err)
			require.Containsf(t, headingAnchors(string(content)), anchor,
				"%s: link %s points to a heading that %s does not have", doc, link, target)
		}
	}
}

func TestGitHubAnchors(t *testing.T) {
	t.Parallel()
	doc := strings.Join([]string{
		"# Stage de implementación de un Direct Run",
		"## `FACTORY_RUNTIME`",
		"### Los **Findings** en el PR",
		"## `.factory/`",
		"## Qué hay en este directorio",
		"## Uso",
		"```",
		"# no es un encabezado",
		"```",
		"## Uso",
		"Texto que no es un encabezado #uso",
	}, "\n")

	require.Equal(t, []string{
		"stage-de-implementación-de-un-direct-run",
		"factory_runtime",
		"los-findings-en-el-pr",
		"factory",
		"qué-hay-en-este-directorio",
		"uso",
		"uso-1",
	}, headingAnchors(doc))
}

func TestMarkdownLinks(t *testing.T) {
	t.Parallel()
	doc := strings.Join([]string{
		"Ver [Preflight](docs/referencia/preflight.md#preflight) y [`go.mod`](go.mod).",
		"Un `[código](no-es-enlace.md)` no cuenta, ni ``[este](tampoco.md)``.",
		"```",
		"[en un bloque](bloque.md)",
		"```",
		"Y una [**Brief**](#brief).",
	}, "\n")

	require.Equal(t, []string{"docs/referencia/preflight.md#preflight", "go.mod", "#brief"}, markdownLinks(doc))
}

var (
	fenceLine    = regexp.MustCompile("^\\s*(```|~~~)")
	headingLine  = regexp.MustCompile(`^#{1,6}\s+(.*?)\s*#*\s*$`)
	doubleCode   = regexp.MustCompile("``[^`]*``")
	singleCode   = regexp.MustCompile("`[^`]*`")
	markdownLink = regexp.MustCompile(`\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	headingLink  = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
)

// proseLines are the lines of a markdown document outside its code blocks.
func proseLines(doc string) []string {
	var lines []string
	inCode := false
	for line := range strings.SplitSeq(doc, "\n") {
		if fenceLine.MatchString(line) {
			inCode = !inCode
			continue
		}
		if !inCode {
			lines = append(lines, line)
		}
	}
	return lines
}

// markdownLinks are the targets of the links of doc, outside code blocks and
// inline code.
func markdownLinks(doc string) []string {
	var links []string
	for _, line := range proseLines(doc) {
		line = doubleCode.ReplaceAllString(line, "x")
		line = singleCode.ReplaceAllString(line, "x")
		for _, m := range markdownLink.FindAllStringSubmatch(line, -1) {
			links = append(links, m[1])
		}
	}
	return links
}

// headingAnchors are the anchors GitHub gives to the headings of doc: the text
// without its markup, in lowercase, without punctuation and with a hyphen for
// each space; a repeated anchor gets the suffix -1, -2 and so on.
func headingAnchors(doc string) []string {
	var anchors []string
	seen := map[string]int{}
	for _, line := range proseLines(doc) {
		m := headingLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		text := headingLink.ReplaceAllString(m[1], "$1")
		var b strings.Builder
		for _, r := range strings.ToLower(text) {
			switch {
			case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
				b.WriteRune(r)
			case r == ' ':
				b.WriteRune('-')
			}
		}
		anchor := b.String()
		if n := seen[anchor]; n > 0 {
			seen[anchor]++
			anchor += "-" + strconv.Itoa(n)
		} else {
			seen[anchor] = 1
		}
		anchors = append(anchors, anchor)
	}
	return anchors
}
