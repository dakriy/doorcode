package entrypoint_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/dakriy/doorcode/internal/testsupport"
)

// The codes the attempts tests enter: Cid's, a door commander's, which
// any door lets in, one nobody has, which every door denies, and Eve's,
// which every door denies because her account has expired.
const (
	lets    = "222222"
	wrong   = "999999"
	expired = "333333"
)

// attemptsHead is the head of the dashboard's attempts per entry table.
var attemptsHead = []string{"Door", "Tries per entry", "Entries", "Gave up"}

// attemptsTable labels the dashboard's attempts per entry table.
const attemptsTable = "Keypad overview"

// enterAt has digits entered at the keypad of the door whose id is door
// at the RFC 3339 time at, and the server check them.
func (k *keypad) enterAt(door, at, digits string) {
	k.t.Helper()
	k.checks++
	k.f.ClockStub.Set(at)
	k.f.BrokerStub.Inject("doorcode/doors/"+door+"/check", testsupport.CBOR(map[string]any{"v": 1, "request_id": "a" + testsupport.Itoa(k.checks), "digits": digits}))
	run(k.t, k.a)
}

// tries has each try's codes entered at the door whose id is door on
// Monday 5 January, as triesOn enters them.
func (k *keypad) tries(door string, tries ...[]string) {
	k.t.Helper()
	k.triesOn("2026-01-05", door, tries...)
}

// triesOn has each try's codes entered at the door whose id is door on
// the date day from 10:00 UTC, as triesFrom enters them.
func (k *keypad) triesOn(day, door string, tries ...[]string) {
	k.t.Helper()
	k.triesFrom(day, 10, door, tries...)
}

// triesFrom has each try's codes entered at the door whose id is door on
// the date day, ten seconds apart, each try two minutes after the one
// before, from hour o'clock UTC; the clock then reads noon on Monday 5
// January.
func (k *keypad) triesFrom(day string, hour int, door string, tries ...[]string) {
	k.t.Helper()
	for i, try := range tries {
		for j, digits := range try {
			k.enterAt(door, day+"T"+twoDigits(hour+i*2/60)+":"+twoDigits(i*2%60)+":"+twoDigits(j*10)+"Z", digits)
		}
	}
	k.f.ClockStub.Set("2026-01-05T12:00:00Z")
}

// repeated is n copies of try.
func repeated(n int, try ...string) [][]string {
	out := [][]string{}
	for range n {
		out = append(out, try)
	}
	return out
}

// attemptsSite is the keypad site with the doors Dock (2) to Yard (8)
// beside Lobby (1).
func attemptsSite(t *testing.T) *keypad {
	t.Helper()
	k := keypadSite(t, testsupport.NewFactory())
	for _, name := range []string{"Dock", "Attic", "Cellar", "Annex", "Garage", "Roof", "Yard"} {
		createDoor(t, k.b, `{"name":"`+name+`"}`)
	}
	return k
}

func TestTheDashboardListsTheFiveDoorsWhoseEntriesTookTheMostAttempts(t *testing.T) {
	t.Parallel()
	k := attemptsSite(t)
	k.tries("1", repeated(6, lets)...)
	k.tries("2", append(append(repeated(3, lets), []string{wrong, lets, wrong}, []string{wrong, wrong}), repeated(1, wrong, lets)...)...)
	k.tries("3", append(repeated(5, lets), []string{wrong, wrong, lets})...)
	k.tries("4", repeated(4, wrong, wrong, lets)...)
	k.tries("5", repeated(5, wrong, lets)...)
	k.tries("6", repeated(6, wrong, lets)...)
	k.tries("7", append(repeated(4, lets), []string{wrong, lets})...)
	k.tries("8", repeated(5, wrong, lets)...)
	send(t, k.b, "DELETE", "/api/v1/doors/3", "", 204)

	page := pageOf(k.b.Get("/admin?range=today"))
	api := send(t, k.b, "GET", "/api/v1/stats/entries?range=today", "", 200).Body

	door := func(id, name string, deleted bool, entries, attempts int, perEntry string, firstTry, gaveUp int) string {
		return `{"door":{"id":` + id + `,"name":"` + name + `"},"deleted":` + map[bool]string{true: "true", false: "false"}[deleted] +
			`,"entries":` + testsupport.Itoa(entries) + `,"attempts":` + testsupport.Itoa(attempts) + `,"attempts_per_entry":` + perEntry +
			`,"first_try":` + testsupport.Itoa(firstTry) + `,"gave_up":` + testsupport.Itoa(gaveUp) + `}`
	}
	want := []any{
		[][]string{
			attemptsHead, {"Garage", "2.00", "6", "0"}, {"Annex", "2.00", "5", "0"}, {"Yard", "2.00", "5", "0"},
			{"Dock", "1.40", "5", "1"}, {"Attic (deleted)", "1.33", "6", "0"},
		},
		testsupport.JSON(`[` + door("6", "Garage", false, 6, 12, "2", 0, 0) + `,` + door("5", "Annex", false, 5, 10, "2", 0, 0) + `,` +
			door("8", "Yard", false, 5, 10, "2", 0, 0) + `,` + door("2", "Dock", false, 5, 7, "1.4", 3, 1) + `,` +
			door("3", "Attic", true, 6, 8, "1.3333333333333333", 5, 0) + `,` + door("7", "Roof", false, 5, 6, "1.2", 4, 0) + `,` +
			door("1", "Lobby", false, 6, 6, "1", 6, 0) + `]`),
	}
	if diff := cmp.Diff(want, []any{page.Tables[attemptsTable], testsupport.JSONAt(api, "/attempts")}); diff != "" {
		t.Errorf("attempts per entry on the page and in the API (-want +got):\n%s", diff)
	}
}

func TestAPauseOfMoreThanAMinuteStartsANewTryAtTheDoor(t *testing.T) {
	t.Parallel()
	k := attemptsSite(t)
	for _, check := range []struct{ at, digits string }{
		{"2026-01-05T10:00:00Z", wrong}, {"2026-01-05T10:01:00Z", lets},
		{"2026-01-05T10:10:00Z", wrong}, {"2026-01-05T10:11:01Z", lets},
		{"2026-01-05T10:20:00Z", wrong}, {"2026-01-05T10:20:30Z", wrong}, {"2026-01-05T10:21:30Z", wrong}, {"2026-01-05T10:22:30Z", lets},
		{"2026-01-05T10:30:00Z", lets}, {"2026-01-05T10:31:00Z", lets},
		{"2026-01-05T10:40:00Z", wrong}, {"2026-01-05T10:50:00Z", lets},
	} {
		k.enterAt("1", check.at, check.digits)
	}
	k.f.ClockStub.Set("2026-01-05T12:00:00Z")

	page := pageOf(k.b.Get("/admin?range=today"))

	if diff := cmp.Diff([][]string{attemptsHead, {"Lobby", "1.80", "5", "2"}}, page.Tables[attemptsTable]); diff != "" {
		t.Errorf("attempts per entry (-want +got):\n%s", diff)
	}
}

func TestTheKeypadCardCountsTheCodesOfTheChosenRange(t *testing.T) {
	t.Parallel()
	k := attemptsSite(t)
	for _, check := range []struct{ at, digits string }{
		{"2025-11-20T10:00:00Z", wrong}, {"2025-11-20T10:00:10Z", wrong}, {"2025-11-20T10:00:20Z", lets},
		{"2025-12-06T23:59:30Z", wrong}, {"2025-12-07T00:00:00Z", lets},
	} {
		k.enterAt("1", check.at, check.digits)
	}
	k.triesOn("2026-01-04", "1", repeated(4, wrong, lets)...)
	k.tries("1", repeated(5, lets)...)

	got := map[string]any{}
	for _, chosen := range []string{"today", "30d", "90d"} {
		got["page "+chosen] = pageOf(k.b.Get("/admin?range=" + chosen)).Tables[attemptsTable]
		got["API "+chosen] = testsupport.JSONAt(send(t, k.b, "GET", "/api/v1/stats/entries?range="+chosen, "", 200).Body, "/attempts")
	}

	lobby := func(entries, attempts int, perEntry string, firstTry int) any {
		return testsupport.JSON(`[{"door":{"id":1,"name":"Lobby"},"deleted":false,"entries":` + testsupport.Itoa(entries) + `,"attempts":` +
			testsupport.Itoa(attempts) + `,"attempts_per_entry":` + perEntry + `,"first_try":` + testsupport.Itoa(firstTry) + `,"gave_up":0}]`)
	}
	want := map[string]any{
		"page today": [][]string{attemptsHead, {"Lobby", "1.00", "5", "0"}}, "API today": lobby(5, 5, "1", 5),
		"page 30d": [][]string{attemptsHead, {"Lobby", "1.40", "10", "0"}}, "API 30d": lobby(10, 14, "1.4", 6),
		"page 90d": [][]string{attemptsHead, {"Lobby", "1.64", "11", "0"}}, "API 90d": lobby(11, 18, "1.6363636363636365", 5),
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("attempts per entry by range (-want +got):\n%s", diff)
	}
}

func TestAUsersCodeEndsATryEvenWhenTheDoorStaysLocked(t *testing.T) {
	t.Parallel()
	k := attemptsSite(t)
	k.tries("1", []string{wrong, wrong, expired}, []string{expired}, []string{lets}, []string{lets}, []string{wrong, lets}, []string{wrong})

	got := []any{
		pageOf(k.b.Get("/admin?range=today")).Tables[attemptsTable],
		testsupport.JSONAt(send(t, k.b, "GET", "/api/v1/stats/entries?range=today", "", 200).Body, "/attempts"),
		attemptFigures(doorPage(t, k.b, "/admin/doors/1")),
	}

	want := []any{
		[][]string{attemptsHead, {"Lobby", "1.60", "5", "1"}},
		testsupport.JSON(`[{"door":{"id":1,"name":"Lobby"},"deleted":false,"entries":5,"attempts":8,"attempts_per_entry":1.6,"first_try":3,"gave_up":1}]`),
		[]string{"1.60 over 5 entries", "3", "1"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("dashboard row, API, door page figures (-want +got):\n%s", diff)
	}
}

func TestTheDashboardExplainsEachKeypadFigureInATip(t *testing.T) {
	t.Parallel()
	k := attemptsSite(t)
	k.tries("1", repeated(5, lets)...)

	got := pageOf(k.b.Get("/admin?range=today")).Tips

	want := map[string]string{
		"About Tries per entry": "Codes entered until one was recognised, on average in this range; codes under 60 s apart are one try.",
		"About Entries":         "Tries that ended with a recognised code; doors with fewer than 5 are not listed.",
		"About Gave up":         "Tries where no code was recognised.",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("tips (-want +got):\n%s", diff)
	}
}
