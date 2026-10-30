package markdown_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
	"time"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/fixtures"
	"github.com/myerscode/tiv/internal/markdown"
	"github.com/myerscode/tiv/internal/summary"
	"github.com/myerscode/tiv/internal/view"
)

// Instance keys are the one part of a terraform address that holds arbitrary
// text, and they reach every heading and table that names a resource or
// module. These keys try a link, an image, raw HTML, emphasis and a code span
// that would close early.
const (
	moduleKey   = `[click me](https://evil.example)`
	resourceKey = "<img src=https://tracker.example/p.png> **bold** `x"
)

var (
	moduleAddress   = `module.app["` + moduleKey + `"]`
	resourceAddress = moduleAddress + `.aws_s3_bucket.site["` + resourceKey + `"]`
)

// injected is what a Markdown reader would act on if any key escaped: a link,
// an image or tag, and emphasis.
var injected = []string{"](https://evil.example)", "<img", "**bold**"}

// backslashEscape matches a backslash-escaped ASCII punctuation character,
// which a Markdown reader shows as that character rather than reading it.
var backslashEscape = regexp.MustCompile("\\\\[!-/:-@\\[-`{-~]")

// readable returns the text a Markdown reader interprets as markup: the
// document with every fenced block and code span removed, and every escaped
// character replaced, since a reader treats all of those as literal. Code
// spans follow CommonMark: a backtick run opens one, closed by the next run of
// exactly the same length. Escapes are resolved first, as a reader does, so an
// escaped backtick does not open a span.
func readable(doc string) string {
	doc = backslashEscape.ReplaceAllString(doc, "§")
	var out strings.Builder
	var fence string
	for _, line := range strings.SplitAfter(doc, "\n") {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, "`") == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") {
			fence = trimmed[:len(trimmed)-len(strings.TrimLeft(trimmed, "`"))]
			continue
		}
		out.WriteString(stripCodeSpans(line))
	}
	return out.String()
}

func stripCodeSpans(line string) string {
	var out strings.Builder
	for i := 0; i < len(line); {
		if line[i] != '`' {
			out.WriteByte(line[i])
			i++
			continue
		}
		run := i
		for run < len(line) && line[run] == '`' {
			run++
		}
		opener := line[i:run]
		closeAt := -1
		for j := run; j < len(line); {
			if line[j] != '`' {
				j++
				continue
			}
			k := j
			for k < len(line) && line[k] == '`' {
				k++
			}
			if k-j == len(opener) {
				closeAt = k
				break
			}
			j = k
		}
		if closeAt == -1 {
			out.WriteString(opener)
			i = run
			continue
		}
		i = closeAt
	}
	return out.String()
}

func assertNoMarkupEscapes(t *testing.T, doc string) {
	t.Helper()
	text := readable(doc)
	for _, markup := range injected {
		if strings.Contains(text, markup) {
			t.Errorf("an instance key reached the document as markup %q", markup)
		}
	}
	if !strings.Contains(doc, "evil.example") {
		t.Error("the instance key is missing from the document entirely")
	}
}

func TestPlan_instanceKeysCannotInjectMarkup(t *testing.T) {
	t.Parallel()

	change := fixtures.Change(resourceAddress, tfjson.Actions{tfjson.ActionCreate}, nil, map[string]any{"bucket": "b"})
	change.ModuleAddress = moduleAddress
	report, err := view.BuildPlan(fixtures.Plan(t, change), "/work")
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := markdown.Plan(&buf, report); err != nil {
		t.Fatal(err)
	}
	assertNoMarkupEscapes(t, buf.String())
}

func TestState_instanceKeysCannotInjectMarkup(t *testing.T) {
	t.Parallel()

	resource := fixtures.Resource(resourceAddress, map[string]any{"bucket": "b"})
	root := &tfjson.StateModule{ChildModules: []*tfjson.StateModule{
		{Address: moduleAddress, Resources: []*tfjson.StateResource{resource}},
	}}
	report, err := view.BuildState(fixtures.State(t, root, nil), "/work")
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := markdown.State(&buf, report); err != nil {
		t.Fatal(err)
	}
	assertNoMarkupEscapes(t, buf.String())
}

func TestSummary_valuesAndNotesCannotInjectMarkup(t *testing.T) {
	t.Parallel()

	s := &summary.Summary{
		State: &summary.StateInfo{
			Source:          "local file",
			BackendLocation: "s3://" + moduleKey,
			ResourceCount:   1,
			ManagedCount:    1,
			Modules:         []string{moduleAddress},
		},
		PlanNote: "could not read plan file " + resourceKey + "\n# Injected heading\n<div>",
	}

	var buf bytes.Buffer
	if err := markdown.Summary(&buf, s, nil); err != nil {
		t.Fatal(err)
	}
	doc := buf.String()
	assertNoMarkupEscapes(t, doc)
	if strings.Contains(readable(doc), "\n# Injected heading") || strings.Contains(readable(doc), "\n<div>") {
		t.Error("a multi-line note started a block of its own")
	}
}

func TestPlan_outputValueStartingWithBacktickStaysInCode(t *testing.T) {
	t.Parallel()

	raw := fixtures.Marshal(t, &tfjson.Plan{
		FormatVersion: "1.2",
		OutputChanges: map[string]*tfjson.Change{
			"cmd": {Actions: tfjson.Actions{tfjson.ActionCreate}, After: "`rm -rf` [link](https://evil.example)"},
		},
	})
	report, err := view.BuildPlan(raw, "/work")
	if err != nil {
		t.Fatal(err)
	}
	report.GeneratedAt = time.Time{}

	var buf bytes.Buffer
	if err := markdown.Plan(&buf, report); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readable(buf.String()), "](https://evil.example)") {
		t.Error("an output value starting with a backtick closed its code span early")
	}
}
