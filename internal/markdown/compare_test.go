package markdown_test

import (
	"bytes"
	"strings"
	"testing"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/compare"
	"github.com/myerscode/tiv/internal/fixtures"
	"github.com/myerscode/tiv/internal/markdown"
	"github.com/myerscode/tiv/internal/view"
)

func planOf(t *testing.T, changes ...*tfjson.ResourceChange) *view.Report {
	t.Helper()
	r, err := view.BuildPlan(fixtures.Plan(t, changes...), "/work")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func comparisonMarkdown(t *testing.T, base, head *view.Report) string {
	t.Helper()
	c, err := compare.Plans(base, head, "base.json", "head.json")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := markdown.Comparison(&buf, c); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestComparison_listsEachDifference(t *testing.T) {
	t.Parallel()

	create := tfjson.Actions{tfjson.ActionCreate}
	base := planOf(t,
		fixtures.Change("aws_s3_bucket.dropped", create, nil, map[string]any{"bucket": "d"}),
		fixtures.Change("aws_s3_bucket.retuned", create, nil, map[string]any{"acl": "private"}),
	)
	head := planOf(t,
		fixtures.Change("aws_s3_bucket.added", create, nil, map[string]any{"bucket": "a"}),
		fixtures.Change("aws_s3_bucket.retuned", create, nil, map[string]any{"acl": "public-read"}),
	)
	doc := comparisonMarkdown(t, base, head)

	for _, want := range []string{
		"## Only in the head plan", "`aws_s3_bucket.added`",
		"## Only in the base plan", "`aws_s3_bucket.dropped`",
		"## Planned differently", "### `aws_s3_bucket.retuned`",
		"| `acl` | `private` | `public-read` |",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("comparison is missing %q:\n%s", want, doc)
		}
	}
}

func TestComparison_identicalPlans(t *testing.T) {
	t.Parallel()

	r := fixtures.PlanReport(t, "Short")
	doc := comparisonMarkdown(t, r, r)
	if !strings.Contains(doc, "No differences.") || strings.Contains(doc, "## Only in") {
		t.Errorf("identical plans did not read as no differences:\n%s", doc)
	}
}

func TestComparison_warnsAboutAPartialPlan(t *testing.T) {
	t.Parallel()

	raw := fixtures.Marshal(t, map[string]any{"format_version": "1.2", "complete": false, "resource_changes": []any{}})
	partial, err := view.BuildPlan(raw, "/work")
	if err != nil {
		t.Fatal(err)
	}
	doc := comparisonMarkdown(t, partial, fixtures.PlanReport(t, "Short"))
	if !strings.Contains(doc, "> **Warning:** the base plan is partial") {
		t.Errorf("no warning about the partial base plan:\n%s", doc)
	}
}

func TestComparison_addressesAndValuesCannotInjectMarkup(t *testing.T) {
	t.Parallel()

	create := tfjson.Actions{tfjson.ActionCreate}
	address := `aws_s3_bucket.site["` + resourceKey + `"]`
	base := planOf(t, fixtures.Change(address, create, nil, map[string]any{"policy": moduleKey}))
	head := planOf(t,
		fixtures.Change(address, create, nil, map[string]any{"policy": "<img src=x> " + moduleKey + " changed"}),
		fixtures.Change(moduleAddress+".aws_s3_bucket.extra", create, nil, map[string]any{"bucket": "x"}),
	)
	assertNoMarkupEscapes(t, comparisonMarkdown(t, base, head))
}
