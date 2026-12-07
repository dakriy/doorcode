package entrypoint_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/dakriy/doorcode/internal/testsupport"
)

// doorAttemptsNote is the explanation of a door page's code attempts.
const doorAttemptsNote = "Attempts per entry is how many codes an entry took on average. A door's codes entered no more than 60 seconds apart " +
	"are one try: an entry when a code was allowed, taking one attempt plus the codes denied before that one, and given up when none was. " +
	"Baseline is the same figure over the 90 days before this range. A mean over fewer than 5 entries shows —."

// attemptFigures is the code attempts a door's page shows: attempts per
// entry, first try, gave up, and baseline.
func attemptFigures(p testsupport.Page) []string {
	return []string{p.Details["Attempts per entry"], p.Details["First try"], p.Details["Gave up"], p.Details["Baseline"]}
}

func TestADoorPageShowsTheCodeAttemptsOfTheChosenRangeWithTheirBaseline(t *testing.T) {
	t.Parallel()
	k := attemptsSite(t)
	k.triesOn("2025-12-16", "1", append([][]string{{wrong}, {wrong}}, repeated(5, lets)...)...)
	k.triesOn("2026-01-02", "1", repeated(10, lets)...)
	k.triesFrom("2026-01-05", 0, "1", repeated(5, lets)...)
	k.tries("1", repeated(5, wrong, lets)...)
	k.tries("2", repeated(5, wrong)...)

	got := map[string][]string{}
	for _, target := range []string{"/admin/doors/1", "/admin/doors/1?range=6h", "/admin/doors/1?range=7d", "/admin/doors/1?range=30d"} {
		got[target] = attemptFigures(doorPage(t, k.b, target))
	}

	want := map[string][]string{
		"/admin/doors/1":           {"1.50 over 10 entries", "5", "0", "1.00 over 15 entries"},
		"/admin/doors/1?range=6h":  {"2.00 over 5 entries", "0", "0", "1.00 over 20 entries"},
		"/admin/doors/1?range=7d":  {"1.25 over 20 entries", "15", "0", "1.00 over 5 entries"},
		"/admin/doors/1?range=30d": {"1.20 over 25 entries", "20", "2", "— over 0 entries"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("code attempts by range (-want +got):\n%s", diff)
	}
}

func TestADoorPageShowsADashForAMeanOverTooFewEntries(t *testing.T) {
	t.Parallel()
	k := attemptsSite(t)
	k.triesFrom("2026-01-04", 6, "1", repeated(4, lets)...)
	k.tries("1", []string{wrong, lets}, []string{wrong})

	page := doorPage(t, k.b, "/admin/doors/1?range=6h")

	if diff := cmp.Diff([]string{"— over 1 entry", "0", "1", "— over 4 entries"}, attemptFigures(page)); diff != "" {
		t.Errorf("code attempts (-want +got):\n%s", diff)
	}
}

func TestADoorPagesBaselineCountsTheCodesFromThe90DaysBeforeTheRangeUpToItsStart(t *testing.T) {
	t.Parallel()
	k := attemptsSite(t)
	for _, check := range []struct{ at, digits string }{
		{"2025-10-06T11:59:59Z", wrong},
		{"2025-10-06T12:00:00Z", lets}, {"2025-10-06T12:02:00Z", lets}, {"2025-10-06T12:04:00Z", lets}, {"2025-10-06T12:06:00Z", lets},
		{"2025-10-06T12:08:00Z", lets},
		{"2026-01-04T11:59:30Z", wrong}, {"2026-01-04T11:59:50Z", lets},
		{"2026-01-04T12:00:00Z", wrong}, {"2026-01-04T12:00:10Z", lets},
	} {
		k.enterAt("1", check.at, check.digits)
	}
	k.tries("1", repeated(4, lets)...)

	page := doorPage(t, k.b, "/admin/doors/1")

	if diff := cmp.Diff([]string{"1.20 over 5 entries", "4", "0", "1.17 over 6 entries"}, attemptFigures(page)); diff != "" {
		t.Errorf("code attempts (-want +got):\n%s", diff)
	}
}
