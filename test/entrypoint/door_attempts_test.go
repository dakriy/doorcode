package entrypoint_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/dakriy/doorcode/internal/testsupport"
)

// attemptFigures is the code attempts a door's page shows: tries per
// entry, first try, and gave up.
func attemptFigures(p testsupport.Page) []string {
	return []string{p.Details["Tries per entry"], p.Details["First try"], p.Details["Gave up"]}
}

func TestADoorPageShowsTheCodeAttemptsOfTheChosenRange(t *testing.T) {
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
		"/admin/doors/1":           {"1.50 over 10 entries", "5", "0"},
		"/admin/doors/1?range=6h":  {"2.00 over 5 entries", "0", "0"},
		"/admin/doors/1?range=7d":  {"1.25 over 20 entries", "15", "0"},
		"/admin/doors/1?range=30d": {"1.20 over 25 entries", "20", "2"},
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

	if diff := cmp.Diff([]string{"— over 1 entry", "0", "1"}, attemptFigures(page)); diff != "" {
		t.Errorf("code attempts (-want +got):\n%s", diff)
	}
}
