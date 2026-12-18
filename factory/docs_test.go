package factory_test

import (
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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

// markdownFiles are the .md under root, without walking the directory skip.
func markdownFiles(root, skip string) ([]string, error) {
	var docs []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path == skip {
			return filepath.SkipDir
		}
		if !d.IsDir() && filepath.Ext(path) == ".md" {
			docs = append(docs, path)
		}
		return nil
	})
	return docs, err
}

// sizedDocs are the documents under the limit: the ones at the root of the
// factory and every .md of docs/ except the ADRs, which record a decision and
// are not split.
func sizedDocs(t *testing.T) []string {
	t.Helper()
	inDocs, err := markdownFiles("docs", filepath.Join("docs", "adr"))
	require.NoError(t, err)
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

// brokenLinks checks the relative links of every .md under root, ADRs
// included, except the ones of root/templates, which are written for the root
// of a client. It returns one message per link that leaves root, points to a
// path that does not exist, has an anchor into a directory or has an anchor
// that its target does not have.
func brokenLinks(root string) ([]string, error) {
	docs, err := markdownFiles(root, filepath.Join(root, "templates"))
	if err != nil {
		return nil, err
	}
	var broken []string
	for _, doc := range docs {
		data, err := os.ReadFile(doc) //nolint:gosec // the walk of root chooses the path
		if err != nil {
			return nil, err
		}
		for _, link := range markdownLinks(string(data)) {
			if problem := linkProblem(root, doc, link); problem != "" {
				broken = append(broken, fmt.Sprintf("%s: link %s %s", doc, link, problem))
			}
		}
	}
	return broken, nil
}

// linkProblem says what is wrong with link of doc, a document under root, or
// is empty when the link is external or its target and anchor exist.
func linkProblem(root, doc, link string) string {
	if strings.Contains(link, "://") || strings.HasPrefix(link, "mailto:") {
		return ""
	}
	rawPath, rawAnchor, _ := strings.Cut(link, "#")
	target := doc
	if rawPath != "" {
		p, err := url.PathUnescape(rawPath)
		if err != nil {
			return "is not a valid path: " + err.Error()
		}
		target = filepath.Join(filepath.Dir(doc), filepath.FromSlash(p))
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "leaves " + root
	}
	info, err := os.Stat(target)
	if err != nil {
		return "points to a path that does not exist"
	}
	if rawAnchor == "" {
		return ""
	}
	if info.IsDir() {
		return "has an anchor into a directory"
	}
	anchor, err := url.PathUnescape(rawAnchor)
	if err != nil {
		return "has an invalid anchor: " + err.Error()
	}
	content, err := os.ReadFile(target) //nolint:gosec // a target that leaves root was rejected above
	if err != nil {
		return "points to a file that cannot be read: " + err.Error()
	}
	if !slices.Contains(headingAnchors(string(content)), anchor) {
		return "points to a heading that " + target + " does not have"
	}
	return ""
}

func TestDocs_LinksPointToAnExistingTarget(t *testing.T) {
	t.Parallel()

	broken, err := brokenLinks(".")

	require.NoError(t, err)
	require.Empty(t, broken)
}

func TestBrokenLinks(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		link    string
		problem string
	}{
		{name: "an existing file", link: "../otro.md"},
		{name: "an existing directory", link: "../sub/"},
		{name: "an anchor with accents and backticks", link: "../otro.md#qué-hace-esto"},
		{name: "an anchor of the same document", link: "#propio"},
		{name: "an external link", link: "https://example.com/falta.md#nada"},
		{name: "a file that does not exist", link: "../falta.md", problem: "points to a path that does not exist"},
		{name: "an anchor that the target lacks", link: "../otro.md#otra", problem: "does not have"},
		{name: "an anchor into a directory", link: "../sub/#algo", problem: "has an anchor into a directory"},
		{name: "a link that leaves the root", link: "../../afuera.md", problem: "leaves"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			parent := t.TempDir()
			root := filepath.Join(parent, "factory")
			writeFile(t, parent, "afuera.md", "# Afuera\n")
			writeFile(t, root, "otro.md", "# Otro\n\n## Qué `hace` **esto**\n")
			writeFile(t, root, "sub/dentro.md", "# Dentro\n")
			writeFile(t, root, "docs/doc.md", "# Propio\n\nVer [esto]("+tt.link+").\n")

			broken, err := brokenLinks(root)

			require.NoError(t, err)
			if tt.problem == "" {
				require.Empty(t, broken)
				return
			}
			require.Len(t, broken, 1)
			require.Contains(t, broken[0], tt.problem)
		})
	}
}

func TestBrokenLinks_ChecksTheADRsAndSkipsTheTemplates(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeFile(t, root, "docs/adr/0001-algo.md", "Ver [nada](falta.md).\n")
	writeFile(t, root, "templates/AGENTS.md", "Ver [la regla](factory/docs/to-tickets.md).\n")

	broken, err := brokenLinks(root)

	require.NoError(t, err)
	require.Len(t, broken, 1)
	require.Contains(t, broken[0], filepath.Join("docs", "adr", "0001-algo.md"))
}

// referenceDocPath matches a path to a document of the reference.
var referenceDocPath = regexp.MustCompile(`(?:factory/)?(docs/referencia/[a-z-]+\.md)`)

func TestFactoryMk_NamesReferenceDocsThatExist(t *testing.T) {
	t.Parallel()
	mk, err := os.ReadFile("factory.mk")
	require.NoError(t, err)

	var named []string
	for line := range strings.SplitSeq(string(mk), "\n") {
		for _, m := range referenceDocPath.FindAllStringSubmatch(line, -1) {
			named = append(named, m[1])
			require.FileExists(t, filepath.FromSlash(m[1]), "factory.mk names it in: %s", line)
		}
	}
	require.Contains(t, named, "docs/referencia/contrato-del-cliente.md", "the comment of the include")
	require.Contains(t, named, "docs/referencia/runtime.md", "the help of the target factory")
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
