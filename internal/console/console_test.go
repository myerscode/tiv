package console_test

import (
	"encoding/json"
	"maps"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"
	"github.com/charmbracelet/x/term"
	tfjson "github.com/hashicorp/terraform-json"
	"github.com/myerscode/tiv/internal/console"
	"github.com/myerscode/tiv/internal/fixtures"
	"github.com/myerscode/tiv/internal/view"
)

// The console has no timers and no asynchronous work beyond the search
// cursor's blink, so a test never needs to wait for anything: it sends every
// key, then q, and reads the frame the program was showing when it quit.
// FinalModel blocks until Run returns and messages are handled in order, so
// the frame reflects every key with no polling.

const (
	width  = 120
	height = 40
)

// start runs the console for a report at the standard size.
func start(t *testing.T, report *view.Report) *teatest.TestModel {
	t.Helper()
	return teatest.NewTestModel(t, console.NewModel(report), teatest.WithInitialTermSize(width, height))
}

// press sends one key. Printable keys carry their text, as a terminal would
// send them; named keys such as enter and escape use their code alone.
func press(tm *teatest.TestModel, keys ...string) {
	for _, k := range keys {
		switch k {
		case "enter":
			tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
		case "esc":
			tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
		case "space":
			tm.Send(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
		default:
			for _, r := range k {
				tm.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
			}
		}
	}
}

// frame quits the program and returns what was on screen, with styling
// stripped so tests read it the way a person would.
func frame(t *testing.T, tm *teatest.TestModel) string {
	t.Helper()
	press(tm, "q")
	model := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second))
	return ansi.Strip(model.View().Content)
}

// lines splits a frame, right-trimmed, dropping the empty tail a final
// newline leaves behind.
func lines(f string) []string {
	out := strings.Split(f, "\n")
	for i := range out {
		out[i] = strings.TrimRight(out[i], " ")
	}
	if len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// footer is the line naming the current selection: the one just under the
// rule that separates the body from the hints.
func footer(t *testing.T, f string) string {
	t.Helper()
	ls := lines(f)
	for i := len(ls) - 1; i > 0; i-- {
		if strings.HasPrefix(ls[i], "─") {
			return ls[i+1]
		}
	}
	t.Fatal("frame has no footer rule")
	return ""
}

// smallState is three resources across two modules with one cross-module
// dependency, so every test knows exactly where each card sits:
//
//	column 0: aws_s3_bucket.assets (root), module.cdn.aws_acm_certificate.site
//	column 1: module.cdn.aws_cloudfront_kvs.site (depends on both)
func smallState(t *testing.T) *view.Report {
	t.Helper()
	report, err := view.BuildState(fixtures.State(t, &tfjson.StateModule{
		Resources: []*tfjson.StateResource{
			fixtures.Resource("aws_s3_bucket.assets", map[string]any{"bucket": "brew-and-bean-assets", "region": "us-east-1"}),
		},
		ChildModules: []*tfjson.StateModule{{
			Address: "module.cdn",
			Resources: []*tfjson.StateResource{
				fixtures.Resource("module.cdn.aws_acm_certificate.site", map[string]any{"domain_name": "brewandbean.coffee"}),
				fixtures.Resource("module.cdn.aws_cloudfront_kvs.site", map[string]any{"enabled": true},
					"aws_s3_bucket.assets", "module.cdn.aws_acm_certificate.site"),
			},
		}},
	}, nil), "/work/shop")
	if err != nil {
		t.Fatalf("building state report: %v", err)
	}
	return report
}

// smallPlan is one change of each visible kind plus a no-op, across two
// modules.
func smallPlan(t *testing.T) *view.Report {
	t.Helper()
	before := map[string]any{"name": "old", "tags": "a"}
	after := map[string]any{"name": "new", "tags": "a"}
	report, err := view.BuildPlan(fixtures.Plan(t,
		fixtures.Change("aws_s3_bucket.assets", tfjson.Actions{tfjson.ActionCreate}, nil, after),
		fixtures.Change("aws_budgets_budget.monthly", tfjson.Actions{tfjson.ActionDelete}, before, nil),
		fixtures.Change("module.cdn.aws_cloudfront_kvs.site", tfjson.Actions{tfjson.ActionUpdate}, before, after),
		fixtures.Change("module.cdn.aws_cloudfront_function.rw", tfjson.Actions{tfjson.ActionDelete, tfjson.ActionCreate}, before, after),
		fixtures.Change("aws_route53_zone.shop", tfjson.Actions{tfjson.ActionNoop}, before, before),
	), "/work/shop")
	if err != nil {
		t.Fatalf("building plan report: %v", err)
	}
	return report
}

func TestConsole_stateRendersReport(t *testing.T) {
	t.Parallel()

	tm := start(t, fixtures.StateReport(t, "Venti"))
	f := frame(t, tm)

	for _, want := range []string{
		"state console",
		"26 resources",
		"3 data sources",
		"5 outputs",
		"resource",
		"data source",
		"depends on",
		"used by",
		"aws_budgets_budget.monthly",
	} {
		if !strings.Contains(f, want) {
			t.Errorf("frame is missing %q", want)
		}
	}
	if !strings.Contains(f, "┏") {
		t.Error("no card is drawn as selected")
	}
}

func TestConsole_planRendersChanges(t *testing.T) {
	t.Parallel()

	tm := start(t, smallPlan(t))
	f := frame(t, tm)

	for _, want := range []string{
		"plan console",
		"+1 add", "~1 change", "−1 destroy", "±1 replace", "1 unchanged (u)",
		// The legend keys only the actions present.
		"■ create", "■ update", "■ delete", "■ replace",
		// Cards lead with their action sign.
		"+ aws_s3_bucket.assets",
		"− aws_budgets_budget.monthly",
		"~ aws_cloudfront_kvs.site",
		"± aws_cloudfront_function.rw",
	} {
		if !strings.Contains(f, want) {
			t.Errorf("frame is missing %q", want)
		}
	}
	if strings.Contains(f, "■ read") {
		t.Error("legend keys read, which this plan does not have")
	}
	if strings.Contains(f, "aws_route53_zone.shop") {
		t.Error("the no-op is shown without being asked for")
	}
}

func TestConsole_expandShowsAttributes(t *testing.T) {
	t.Parallel()

	t.Run("state resource shows its values", func(t *testing.T) {
		t.Parallel()
		tm := start(t, smallState(t))
		press(tm, "space")
		f := frame(t, tm)
		for _, want := range []string{"bucket = brew-and-bean-assets", "region = us-east-1"} {
			if !strings.Contains(f, want) {
				t.Errorf("expanded card is missing %q", want)
			}
		}
	})

	t.Run("plan change shows before and after", func(t *testing.T) {
		t.Parallel()
		tm := start(t, smallPlan(t))
		// First card is the delete in root: only a before side.
		press(tm, "space")
		f := frame(t, tm)
		if !strings.Contains(f, "- old") {
			t.Error("delete is missing its before value")
		}
		if strings.Contains(f, "+ old") || strings.Contains(f, "+ new") {
			t.Error("delete shows an after side it cannot have")
		}
	})

	t.Run("x collapses everything", func(t *testing.T) {
		t.Parallel()
		tm := start(t, smallState(t))
		press(tm, "space", "j", "space", "x")
		f := frame(t, tm)
		if strings.Contains(f, " = ") {
			t.Error("attributes are still shown after collapsing all")
		}
	})
}

// The console explains a plan the way terraform plan does: why an action was
// chosen, what drifted, what moved, what is imported, and what outputs change.
func TestConsole_planExplains(t *testing.T) {
	t.Parallel()

	values := map[string]any{"id": "x", "comment": "managed"}
	edited := map[string]any{"id": "x", "comment": "edited by hand"}

	t.Run("drift has a count, a colour key, and cards of its own", func(t *testing.T) {
		t.Parallel()
		plan := tfjson.Plan{
			FormatVersion: "1.2",
			ResourceDrift: []*tfjson.ResourceChange{
				fixtures.Change("aws_route53_zone.shop", tfjson.Actions{tfjson.ActionUpdate}, values, edited),
				fixtures.Change("aws_s3_bucket.assets", tfjson.Actions{tfjson.ActionUpdate}, values, edited),
			},
			ResourceChanges: []*tfjson.ResourceChange{
				fixtures.Change("aws_route53_zone.shop", tfjson.Actions{tfjson.ActionUpdate}, edited, values),
				fixtures.Change("aws_s3_bucket.assets", tfjson.Actions{tfjson.ActionNoop}, edited, edited),
			},
		}
		report, err := view.BuildPlan(fixtures.Marshal(t, plan), "/work/shop")
		if err != nil {
			t.Fatalf("building plan report: %v", err)
		}
		tm := start(t, report)
		press(tm, "t") // the list has room for the whole address and its badge
		f := frame(t, tm)
		for _, want := range []string{"≠2 drifted", "■ drift", "≠ aws_s3_bucket.assets", "~ aws_route53_zone.shop drifted"} {
			if !strings.Contains(f, want) {
				t.Errorf("frame is missing %q:\n%s", want, f)
			}
		}

		// The bucket only drifted, so it is a drift card even though the plan
		// leaves it alone, and its detail is the drift itself.
		tm = start(t, report)
		press(tm, "j", "space")
		f = frame(t, tm)
		if !strings.Contains(f, "- managed") || !strings.Contains(f, "+ edited by hand") {
			t.Errorf("drift card does not show what changed outside Terraform:\n%s", f)
		}
		if got := footer(t, f); !strings.Contains(got, "changed outside Terraform") {
			t.Errorf("footer = %q, want the drift label", got)
		}
	})

	t.Run("the footer says why terraform chose the action", func(t *testing.T) {
		t.Parallel()
		rc := fixtures.Change("aws_sqs_queue.q", tfjson.Actions{tfjson.ActionDelete, tfjson.ActionCreate}, values, edited)
		rc.ActionReason = tfjson.ActionReasonReplaceBecauseCannotUpdate
		report, err := view.BuildPlan(fixtures.Plan(t, rc), "/work/shop")
		if err != nil {
			t.Fatalf("building plan report: %v", err)
		}
		tm := start(t, report)
		press(tm, "space")
		f := frame(t, tm)
		if got := footer(t, f); !strings.Contains(got, "replace (delete then create) · cannot be updated in place") {
			t.Errorf("footer = %q, want the label and the reason", got)
		}
		if !strings.Contains(f, "cannot be updated in place") {
			t.Error("the expanded card does not repeat the reason")
		}
	})

	t.Run("moves and imports are noted on the card and counted in the header", func(t *testing.T) {
		t.Parallel()
		moved := fixtures.Change("module.shop.aws_sqs_queue.q", tfjson.Actions{tfjson.ActionUpdate}, values, edited)
		moved.PreviousAddress = "aws_sqs_queue.old"
		imported := fixtures.Change("aws_s3_bucket.assets", tfjson.Actions{tfjson.ActionNoop}, values, values)
		imported.Change.Importing = &tfjson.Importing{ID: "brew-and-bean-assets"}
		report, err := view.BuildPlan(fixtures.Plan(t, moved, imported), "/work/shop")
		if err != nil {
			t.Fatalf("building plan report: %v", err)
		}
		tm := start(t, report)
		press(tm, "space")
		f := frame(t, tm)
		for _, want := range []string{"1 moved", "moved from aws_sqs_queue.old"} {
			if !strings.Contains(f, want) {
				t.Errorf("frame is missing %q:\n%s", want, f)
			}
		}

		// The import is a no-op until u reveals it, badged where it is listed
		// and explained where it is expanded. Revealing keeps the selection on
		// the queue, so the bucket is one step up.
		tm = start(t, report)
		press(tm, "u", "k", "space")
		f = frame(t, tm)
		for _, want := range []string{"aws_s3_bucket.assets import", "import brew-and-bean-assets"} {
			if !strings.Contains(f, want) {
				t.Errorf("frame is missing %q:\n%s", want, f)
			}
		}
	})

	t.Run("changed outputs are counted", func(t *testing.T) {
		t.Parallel()
		plan := tfjson.Plan{
			FormatVersion:   "1.2",
			ResourceChanges: []*tfjson.ResourceChange{fixtures.Change("aws_s3_bucket.assets", tfjson.Actions{tfjson.ActionCreate}, nil, values)},
			OutputChanges: map[string]*tfjson.Change{
				"url":   {Actions: tfjson.Actions{tfjson.ActionCreate}, AfterUnknown: true},
				"count": {Actions: tfjson.Actions{tfjson.ActionUpdate}, Before: 2, After: 3},
				"same":  {Actions: tfjson.Actions{tfjson.ActionNoop}, Before: "x", After: "x"},
			},
		}
		report, err := view.BuildPlan(fixtures.Marshal(t, plan), "/work/shop")
		if err != nil {
			t.Fatalf("building plan report: %v", err)
		}
		if f := frame(t, start(t, report)); !strings.Contains(f, "2 outputs changed") {
			t.Errorf("header does not count the changed outputs:\n%s", f)
		}
	})

	t.Run("an errored or partial plan says so in the header", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name   string
			fields map[string]any
			want   string
		}{
			{name: "errored", fields: map[string]any{"errored": true}, want: "errored: plan incomplete"},
			{name: "partial", fields: map[string]any{"complete": false}, want: "partial plan"},
		} {
			var raw map[string]any
			if err := json.Unmarshal(fixtures.Plan(t, fixtures.Change("aws_s3_bucket.assets", tfjson.Actions{tfjson.ActionCreate}, nil, values)), &raw); err != nil {
				t.Fatalf("decoding fixture: %v", err)
			}
			maps.Copy(raw, tt.fields)
			report, err := view.BuildPlan(fixtures.Marshal(t, raw), "/work/shop")
			if err != nil {
				t.Fatalf("building plan report: %v", err)
			}
			if f := frame(t, start(t, report)); !strings.Contains(lines(f)[0], tt.want) {
				t.Errorf("%s: header line = %q, want it to say %q", tt.name, lines(f)[0], tt.want)
			}
		}
	})
}

// Nested values keep their shape: members sit indented under the object or
// list holding them, the way terraform prints them, instead of as dotted keys.
func TestConsole_expandShowsNestedValues(t *testing.T) {
	t.Parallel()

	t.Run("state object members indent under its name", func(t *testing.T) {
		t.Parallel()
		report, err := view.BuildState(fixtures.State(t, &tfjson.StateModule{Resources: []*tfjson.StateResource{
			fixtures.Resource("aws_s3_bucket.assets", map[string]any{
				"bucket": "assets",
				"tags":   map[string]any{"app": "brew-and-bean"},
			}),
		}}, nil), "/work/shop")
		if err != nil {
			t.Fatalf("building state report: %v", err)
		}
		tm := start(t, report)
		press(tm, "space")
		f := frame(t, tm)
		for _, want := range []string{"bucket = assets", " tags", "   app = brew-and-bean"} {
			if !strings.Contains(f, want) {
				t.Errorf("expanded card is missing %q", want)
			}
		}
		if strings.Contains(f, "tags.app") {
			t.Error("nested value is shown as a dotted key")
		}
	})

	t.Run("plan change shows the group, its changed member and what it hides", func(t *testing.T) {
		t.Parallel()
		rc := fixtures.Change("aws_s3_bucket.assets", tfjson.Actions{tfjson.ActionUpdate},
			map[string]any{"name": "n", "tags": map[string]any{"app": "a", "tier": "api"}},
			map[string]any{"name": "n", "tags": map[string]any{"app": "a", "tier": "web"}})
		report, err := view.BuildPlan(fixtures.Plan(t, rc), "/work/shop")
		if err != nil {
			t.Fatalf("building plan report: %v", err)
		}
		tm := start(t, report)
		press(tm, "space")
		f := frame(t, tm)
		for _, want := range []string{" tags", "   tier", "   - api", "   + web", "   1 unchanged hidden", " 1 unchanged attribute hidden"} {
			if !strings.Contains(f, want) {
				t.Errorf("expanded card is missing %q", want)
			}
		}
	})

	t.Run("the attribute forcing a replacement is called out", func(t *testing.T) {
		t.Parallel()
		rc := fixtures.Change("aws_sqs_queue.alerts", tfjson.Actions{tfjson.ActionDelete, tfjson.ActionCreate},
			map[string]any{"fifo_queue": false}, map[string]any{"fifo_queue": true})
		rc.Change.ReplacePaths = []any{[]any{"fifo_queue"}}
		report, err := view.BuildPlan(fixtures.Plan(t, rc), "/work/shop")
		if err != nil {
			t.Fatalf("building plan report: %v", err)
		}
		tm := start(t, report)
		press(tm, "space")
		if f := frame(t, tm); !strings.Contains(f, "fifo_queue forces replacement") {
			t.Errorf("expanded card does not call out the replacement:\n%s", f)
		}
	})
}

func TestConsole_navigation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		keys []string
		want string // address the footer names afterwards
	}{
		{name: "starts on the first card", keys: nil, want: "aws_s3_bucket.assets"},
		{name: "j moves down the column", keys: []string{"j"}, want: "module.cdn.aws_acm_certificate.site"},
		{name: "k moves back up", keys: []string{"j", "k"}, want: "aws_s3_bucket.assets"},
		{name: "k at the top stays put", keys: []string{"k"}, want: "aws_s3_bucket.assets"},
		{name: "l follows a dependency to the right", keys: []string{"l"}, want: "module.cdn.aws_cloudfront_kvs.site"},
		{name: "h follows it back", keys: []string{"l", "h"}, want: "aws_s3_bucket.assets"},
		{name: "G jumps to the bottom of the column", keys: []string{"G"}, want: "module.cdn.aws_acm_certificate.site"},
		{name: "g jumps back to the top", keys: []string{"G", "g"}, want: "aws_s3_bucket.assets"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm := start(t, smallState(t))
			press(tm, tt.keys...)
			if got := footer(t, frame(t, tm)); !strings.HasPrefix(got, tt.want) {
				t.Errorf("footer = %q, want it to name %q", got, tt.want)
			}
		})
	}
}

func TestConsole_cycleBodies(t *testing.T) {
	t.Parallel()

	// Start on the key-value store, the only resource in column 1, so each
	// body has an unambiguous place for the selection to land.
	tests := []struct {
		name       string
		keys       []string
		wantFooter string
		wantBody   string // something only that body draws
	}{
		{
			name:       "t once is the flat list, same resource",
			keys:       []string{"l", "t"},
			wantFooter: "module.cdn.aws_cloudfront_kvs.site",
			wantBody:   "▌ ●",
		},
		{
			name:       "t twice is the modules, landing on the owner",
			keys:       []string{"l", "t", "t"},
			wantFooter: "module.cdn  2 resources",
			wantBody:   "┃ module.cdn",
		},
		{
			// Leaving the module view lands on the module's first resource by
			// address, not the one the reader came from: the certificate, not
			// the key-value store.
			name:       "t three times is the graph again, on the module's first resource",
			keys:       []string{"l", "t", "t", "t"},
			wantFooter: "module.cdn.aws_acm_certificate.site",
			wantBody:   "╭",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm := start(t, smallState(t))
			press(tm, tt.keys...)
			f := frame(t, tm)
			if got := footer(t, f); !strings.HasPrefix(got, tt.wantFooter) {
				t.Errorf("footer = %q, want it to start %q", got, tt.wantFooter)
			}
			if !strings.Contains(f, tt.wantBody) {
				t.Errorf("frame does not look like the expected body; missing %q", tt.wantBody)
			}
		})
	}
}

func TestConsole_emptyPlan(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		changes []*tfjson.ResourceChange
		want    string
	}{
		{
			name: "nothing in the plan at all",
			want: "No changes. This plan does nothing.",
		},
		{
			name: "only resources left alone",
			changes: []*tfjson.ResourceChange{
				fixtures.Change("aws_route53_zone.shop", tfjson.Actions{tfjson.ActionNoop},
					map[string]any{"name": "shop"}, map[string]any{"name": "shop"}),
			},
			want: "No changes. This plan does nothing. Press u to see what it leaves alone.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			report, err := view.BuildPlan(fixtures.Plan(t, tt.changes...), "/work/shop")
			if err != nil {
				t.Fatalf("building plan report: %v", err)
			}
			f := frame(t, start(t, report))
			if !strings.Contains(f, tt.want) {
				t.Errorf("frame does not say %q", tt.want)
			}
			if !strings.Contains(f, "+0 add") {
				t.Error("counts line should still show, at zero")
			}
		})
	}
}

func TestConsole_emptyState(t *testing.T) {
	t.Parallel()

	report, err := view.BuildState(fixtures.State(t, &tfjson.StateModule{}, nil), "/work/shop")
	if err != nil {
		t.Fatalf("building state report: %v", err)
	}
	f := frame(t, start(t, report))
	if !strings.Contains(f, "This state contains no resources.") {
		t.Error("frame does not say the state is empty")
	}
	if !strings.Contains(f, "nothing selected") {
		t.Error("footer should say nothing is selected")
	}
}

func TestConsole_filterToNothing(t *testing.T) {
	t.Parallel()

	// One managed aws resource and one data source from another provider, so
	// "managed only" plus "provider:random" leaves nothing.
	random := fixtures.Resource("data.random_id.suffix", map[string]any{"hex": "c0ffee"})
	random.ProviderName = "registry.terraform.io/hashicorp/random"
	report, err := view.BuildState(fixtures.State(t, &tfjson.StateModule{
		Resources: []*tfjson.StateResource{
			fixtures.Resource("aws_s3_bucket.assets", map[string]any{"bucket": "assets"}),
			random,
		},
	}, nil), "/work/shop")
	if err != nil {
		t.Fatalf("building state report: %v", err)
	}

	tm := start(t, report)
	press(tm, "m", "p", "p")
	f := frame(t, tm)

	if !strings.Contains(f, "No resources match the active filters. Press m or p to clear them.") {
		t.Error("frame does not explain that the filters hid everything")
	}
	if strings.Contains(f, "contains no resources") {
		t.Error("a filtered-empty body must not read as an empty state")
	}
	if !strings.Contains(f, "resources only") || !strings.Contains(f, "provider:random") {
		t.Error("header should name both active filters")
	}
}

func TestConsole_searchNoMatch(t *testing.T) {
	t.Parallel()

	tm := start(t, smallState(t))
	press(tm, "j", "/", "zzz", "enter")
	f := frame(t, tm)

	if !strings.Contains(f, `no match for "zzz"`) {
		t.Error("frame does not report the failed search")
	}
	if got := footer(t, f); !strings.HasPrefix(got, "module.cdn.aws_acm_certificate.site") {
		t.Errorf("a failed search moved the selection: footer = %q", got)
	}
}

func TestConsole_helpOverlay(t *testing.T) {
	t.Parallel()

	t.Run("? shows the keys", func(t *testing.T) {
		t.Parallel()
		tm := start(t, smallState(t))
		press(tm, "?")
		f := frame(t, tm)
		for _, want := range []string{"state console — keys", "to dependency", "graph/list/modules", "esc or ? to close"} {
			if !strings.Contains(f, want) {
				t.Errorf("help overlay is missing %q", want)
			}
		}
	})

	t.Run("navigation keys are swallowed while it is open", func(t *testing.T) {
		t.Parallel()
		tm := start(t, smallState(t))
		press(tm, "?", "j", "j", "l", "esc")
		if got := footer(t, frame(t, tm)); !strings.HasPrefix(got, "aws_s3_bucket.assets") {
			t.Errorf("keys pressed under the overlay moved the selection: footer = %q", got)
		}
	})

	t.Run("esc closes it", func(t *testing.T) {
		t.Parallel()
		tm := start(t, smallState(t))
		press(tm, "?", "esc")
		if f := frame(t, tm); strings.Contains(f, "— keys") {
			t.Error("overlay is still open after esc")
		}
	})
}

func TestConsole_tinyTerminal(t *testing.T) {
	t.Parallel()

	const w, h = 40, 10
	tm := teatest.NewTestModel(t, console.NewModel(fixtures.StateReport(t, "Venti")), teatest.WithInitialTermSize(w, h))
	press(tm, "j", "space", "l")
	f := frame(t, tm)

	ls := lines(f)
	if len(ls) != h {
		t.Errorf("frame has %d lines, want exactly %d", len(ls), h)
	}
	for i, l := range ls {
		if width := ansi.StringWidth(l); width > w {
			t.Errorf("line %d is %d cells wide, want at most %d: %q", i, width, w, l)
		}
	}
}

func TestRun_noReport(t *testing.T) {
	t.Parallel()

	err := console.Run(t.Context(), &view.Report{Kind: "plan"})
	if err == nil {
		t.Fatal("Run() accepted a report with neither plan nor state")
	}
	if !strings.Contains(err.Error(), "neither plan nor state") {
		t.Errorf("error %q does not say what is missing", err)
	}
}

func TestRun_notATerminal(t *testing.T) {
	t.Parallel()

	if term.IsTerminal(os.Stdout.Fd()) {
		t.Skip("stdout is a terminal; Run would start the console for real")
	}
	err := console.Run(t.Context(), fixtures.StateReport(t, "Short"))
	if err == nil {
		t.Fatal("Run() started without a terminal")
	}
	for _, want := range []string{"interactive terminal", "--console", "--browser"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

// TestConsole_largeReport is the first scale check: five hundred resources
// through every body, with the frame still exactly the terminal's size. It
// says nothing about speed yet, only that volume does not break the geometry.
func TestConsole_largeReport(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		counts string // what the header says about the volume
		report func(t *testing.T) *view.Report
	}{
		{name: "state", counts: "450 resources · 50 data sources", report: func(t *testing.T) *view.Report {
			t.Helper()
			report, err := view.BuildState(fixtures.LargeState(t, 500), "/work/chain")
			if err != nil {
				t.Fatalf("building large state: %v", err)
			}
			return report
		}},
		{name: "plan", counts: "+126 add · ~126 change · −62 destroy · ±62 replace", report: func(t *testing.T) *view.Report {
			t.Helper()
			report, err := view.BuildPlan(fixtures.LargePlan(t, 500), "/work/chain")
			if err != nil {
				t.Fatalf("building large plan: %v", err)
			}
			return report
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm := start(t, tt.report(t))
			// Walk a little, expand one, visit every body, search, and come back.
			press(tm, "j", "j", "space", "l", "t", "j", "t", "space", "t", "/", "b12", "enter", "G")
			f := frame(t, tm)

			ls := lines(f)
			if len(ls) != height {
				t.Errorf("frame has %d lines, want %d", len(ls), height)
			}
			for i, l := range ls {
				if w := ansi.StringWidth(l); w > width {
					t.Errorf("line %d is %d cells wide, want at most %d", i, w, width)
				}
			}
			if !strings.Contains(f, tt.counts) {
				t.Errorf("frame does not show %q", tt.counts)
			}
		})
	}
}
