package entrypoint_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/dakriy/doorcode/internal/testsupport"
)

// The codes the attempts tests enter: Cid's, a door commander's, which
// any door lets in, and one nobody has, which every door denies.
const (
	lets  = "222222"
	wrong = "999999"
)

// attemptsHead is the head of the dashboard's attempts per entry table.
var attemptsHead = []string{"Door", "Attempts", "Entries", "Gave up"}

// attemptsNote is the attempts card's explanation.
const attemptsNote = "A try to get in is a door's codes entered no more than 60 seconds apart. It is an entry when a code was allowed, " +
	"and took one attempt plus the codes denied before that one; it is given up when none was. Attempts is the mean per entry, " +
	"the most first, over doors with at least 5 entries in this range."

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
// Monday 5 January, ten seconds apart, each try two minutes after the one
// before, from 10:00 UTC; the clock then reads noon.
func (k *keypad) tries(door string, tries ...[]string) {
	k.t.Helper()
	for i, try := range tries {
		for j, digits := range try {
			k.enterAt(door, "2026-01-05T"+twoDigits(10+i*2/60)+":"+twoDigits(i*2%60)+":"+twoDigits(j*10)+"Z", digits)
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
	if diff := cmp.Diff(want, []any{page.Tables["Attempts per entry"], testsupport.JSONAt(api, "/attempts")}); diff != "" {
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

	page := pageOf(k.b.Get("/admin?range=today"))

	if diff := cmp.Diff([][]string{attemptsHead, {"Lobby", "1.80", "5", "2"}}, page.Tables["Attempts per entry"]); diff != "" {
		t.Errorf("attempts per entry (-want +got):\n%s", diff)
	}
}

func TestTheAttemptsCardCountsOnlyTheCodesEnteredInTheRange(t *testing.T) {
	t.Parallel()
	k := attemptsSite(t)
	k.enterAt("1", "2026-01-04T23:59:50Z", wrong)
	k.tries("1", repeated(5, lets)...)

	page := pageOf(k.b.Get("/admin?range=today"))

	if diff := cmp.Diff([][]string{attemptsHead, {"Lobby", "1.00", "5", "0"}}, page.Tables["Attempts per entry"]); diff != "" {
		t.Errorf("attempts per entry (-want +got):\n%s", diff)
	}
}
