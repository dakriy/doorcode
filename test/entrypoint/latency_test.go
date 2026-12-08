package entrypoint_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/dakriy/doorcode/internal/testsupport"
)

// reportsUntimed has Lobby's controller report its telemetry as
// reportOf says, but for changed, with no latency, and the server handle
// it.
func (k *keypad) reportsUntimed(changed map[string]any) {
	k.t.Helper()
	fields := reportFields(changed)
	delete(fields, "latency_ms")
	k.publish("doorcode/doors/1/telemetry", testsupport.CBOR(fields))
}

// latencyShown is the latency the telemetry API gives of Lobby's latest
// report, what Lobby's page shows of it, and the latency gauge's samples.
func (k *keypad) latencyShown() []any {
	k.t.Helper()
	sample := testsupport.JSONAt(send(k.t, k.b, "GET", "/api/v1/doors/1/telemetry", "", 200).Body, "/samples")
	samples, _ := sample.([]any)
	last := samples[len(samples)-1].(map[string]any)["latency_ms"]
	gauge := testsupport.Samples(scrapeAs(k.t, k.a.Handler(), k.b), "doorcode_door_latency_seconds")
	return []any{last, doorPage(k.t, k.b, "/admin/doors/1").Details["Latency"], gauge}
}

func TestAReportWithoutALatencyIsKeptAndShownAsNoneAndOneWithALatencyAsIt(t *testing.T) {
	t.Parallel()
	k := keypadSite(t, testsupport.NewFactory())
	k.reportsUntimed(nil)
	k.at("2026-01-05T09:00:30Z")
	untimed := k.latencyShown()
	k.at("2026-01-05T09:01:00Z")
	k.report(map[string]any{"latency_ms": 25})

	k.at("2026-01-05T09:01:30Z")

	want := []any{
		[]any{nil, "None measured", []string{}},
		[]any{25.0, "25 ms", []string{`doorcode_door_latency_seconds{door="Lobby",door_id="1"} 0.025`}},
	}
	if diff := cmp.Diff(want, []any{untimed, k.latencyShown()}); diff != "" {
		t.Errorf("without a latency, with one: API, page, gauge (-want +got):\n%s", diff)
	}
}

func TestAnHourSumsUpTheLatencyOfOnlyTheReportsThatCarryOne(t *testing.T) {
	t.Parallel()
	k := keypadSite(t, testsupport.NewFactory())
	k.at("2026-01-05T09:10:00Z")
	k.reportsUntimed(nil)
	k.at("2026-01-05T09:20:00Z")
	k.report(map[string]any{"latency_ms": 30})
	k.at("2026-01-05T09:30:00Z")
	k.report(map[string]any{"latency_ms": 50})
	k.at("2026-01-05T10:10:00Z")
	k.reportsUntimed(nil)
	k.at("2026-01-05T11:00:00Z")
	run(t, k.a)

	body := send(t, k.b, "GET", "/api/v1/doors/1/telemetry/hourly", "", 200).Body

	want := []any{3.0, 2.0, testsupport.JSON(`{"mean":40,"min":30,"max":50}`), 1.0, 0.0, nil}
	got := []any{testsupport.JSONAt(body, "/rollups/0/samples"), testsupport.JSONAt(body, "/rollups/0/latency_samples"), testsupport.JSONAt(body, "/rollups/0/latency_ms"),
		testsupport.JSONAt(body, "/rollups/1/samples"), testsupport.JSONAt(body, "/rollups/1/latency_samples"), testsupport.JSONAt(body, "/rollups/1/latency_ms")}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("each hour's samples, samples with a latency, latency (-want +got):\n%s", diff)
	}
}

func TestTheDashboardWeighsEachHoursLatencyByTheReportsThatCarryOne(t *testing.T) {
	t.Parallel()
	k := keypadSite(t, testsupport.NewFactory())
	for _, r := range []struct {
		at      string
		latency any
	}{
		{"2026-01-05T09:10:00Z", 40}, {"2026-01-05T09:20:00Z", 60},
		{"2026-01-05T10:10:00Z", nil}, {"2026-01-05T10:20:00Z", nil}, {"2026-01-05T10:30:00Z", 110},
		{"2026-01-05T11:10:00Z", nil},
	} {
		k.at(r.at)
		if r.latency == nil {
			k.reportsUntimed(nil)
		} else {
			k.report(map[string]any{"latency_ms": r.latency})
		}
	}
	k.at("2026-01-05T12:00:00Z")
	run(t, k.a)

	body := send(t, k.b, "GET", "/api/v1/stats/doors?range=today", "", 200).Body
	row := pageOf(k.b.Get("/admin?range=today")).Tables["Door uptime"][1]

	want := []any{6.0, 70.0, 50.0, 110.0, nil, "70 ms"}
	got := []any{testsupport.JSONAt(body, "/doors/0/samples"), testsupport.JSONAt(body, "/doors/0/latency_ms"),
		testsupport.JSONAt(body, "/doors/0/trend/0/latency_ms"), testsupport.JSONAt(body, "/doors/0/trend/1/latency_ms"),
		testsupport.JSONAt(body, "/doors/0/trend/2/latency_ms"), row[len(row)-1]}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("samples, mean latency, each hour's, the page's (-want +got):\n%s", diff)
	}
}

func TestADoorWhoseReportsCarryNoLatencyShowsNoneOnTheDashboard(t *testing.T) {
	t.Parallel()
	k := keypadSite(t, testsupport.NewFactory())
	k.at("2026-01-05T09:10:00Z")
	k.reportsUntimed(nil)
	k.at("2026-01-05T10:00:00Z")
	run(t, k.a)

	row := pageOf(k.b.Get("/admin?range=today")).Tables["Door uptime"][1]
	body := send(t, k.b, "GET", "/api/v1/stats/doors?range=today", "", 200).Body

	want := []any{"None measured", 1.0, nil}
	if diff := cmp.Diff(want, []any{row[len(row)-1], testsupport.JSONAt(body, "/doors/0/samples"), testsupport.JSONAt(body, "/doors/0/latency_ms")}); diff != "" {
		t.Errorf("page, samples, latency (-want +got):\n%s", diff)
	}
}

func TestADoorsHourlyLatencyChartLeavesOutTheHoursWithoutOne(t *testing.T) {
	t.Parallel()
	k := keypadSite(t, testsupport.NewFactory())
	k.at("2026-01-05T09:10:00Z")
	k.report(map[string]any{"latency_ms": 30})
	k.at("2026-01-05T10:10:00Z")
	k.reportsUntimed(nil)
	k.at("2026-01-05T11:10:00Z")
	k.report(map[string]any{"latency_ms": 50})
	k.at("2026-01-05T12:00:00Z")
	run(t, k.a)

	got := doorPage(t, k.b, "/admin/doors/1?range=7d").Charts["Latency over the last 7 days"]

	want := testsupport.Chart{Lines: []string{"589.3,125 596.4,5"}, Labels: []string{"50 ms", "30 ms", "Mon 29 Dec 12:00", "Mon 5 Jan 12:00"}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("latency chart (-want +got):\n%s", diff)
	}
}

func TestADoorPageExplainsEachFigureOfItsLiveStateInATipWithTheTimesThatApplyToIt(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	f.StoreStub.SeedSetting("unresponsive_minutes", "10", testsupport.DefaultNow)
	k := keypadSite(t, f)
	send(t, k.b, "PUT", "/api/v1/doors/1/config", `{"overrides":{"held_open_s":"120","telemetry_interval_s":"30"}}`, 200)
	k.report(nil)
	k.at("2026-01-05T09:00:30Z")

	got := testsupport.ParsePage(k.b.Get("/admin/doors/1").Body).Tips

	latency := "Not network latency alone: the time the door took to hand its previous telemetry report to the broker and get the broker's acknowledgement back, measured by the door. " +
		"It takes in the door's own send queue, the Wi-Fi, the network path to the broker, and the broker itself, not the server's handling of the report. " +
		"A report without a measurement shows None measured."
	want := map[string]string{
		"About the state": "Online: the controller is connected to the broker. Offline: it is not. " +
			"Unresponsive: connected, but not heard from for 10 minutes. " +
			"Open: the door sensor reads open. Held open: open for longer than 120 seconds while it should be locked.",
		"About Door": "Open or closed as the door sensor reports it. A sensor whose wires are cut or not connected reads open; " +
			"a door whose sensor terminals are bridged always reads closed.",
		"About Signal": "The Wi-Fi signal strength the controller receives from its access point, in dBm. Closer to 0 is stronger: " +
			"about -50 is excellent, -67 good, below -75 weak, and below -80 the link is likely to drop.",
		"About Latency":                        latency,
		"About Latency over the last 24 hours": latency,
		"About Uptime":                         "How long the controller has run since it last started. It starts again from 0 after a restart, a firmware update, or a loss of power.",
		"About Free memory":                    "The controller's free memory. It should stay about level; one that keeps falling until the controller restarts points to a leak.",
		"About Reconnects": "How often the controller connected to the broker again since it last started; 0 means it has stayed connected since. " +
			"A count that keeps rising points to an unsteady Wi-Fi or network path.",
		"About Mesh layer": "Where the controller sits in the site's Wi-Fi mesh. 0: it connects straight to the building's access point. " +
			"1: it reaches the access point through one other controller, its mesh parent; 2 through two, and so on.",
		"About Mesh parent":     "The door whose controller this one hops through to reach the access point; None at layer 0.",
		"About Mesh children":   "How many controllers hop through this one. They lose their way to the access point while it is down.",
		"About Access point":    "The radio address (BSSID) and channel of the access point the controller is joined to: the building's, or its mesh parent's.",
		"About Last Wi-Fi drop": "Why the controller's Wi-Fi last lost its access point since it started, as its radio reported it.",
		"About Last seen": "When the server last heard anything from the controller: a report, a door event, a code check, or its online status. " +
			"A connected controller silent for 10 minutes is shown unresponsive.",
		"About Last report": "When the controller's latest telemetry report arrived. It reports every 30 seconds.",
		"About Configuration": "Whether the controller runs the configuration it was last sent, by the digest it reports. Up to date: it does. " +
			"Mismatched: it keeps reporting another one. Restarting: it started at least twice since without reporting it. " +
			"Reverted: it gave it up because it could not come online with it.",
		"About Attempts per entry": "Average codes entered per entry; codes under 60 s apart are one try. — when under 5 entries.",
		"About First try":          "Entries whose first code was accepted.",
		"About Gave up":            "Tries where no code was accepted.",
		"About Baseline":           "The same average over the 90 days before this range; — when under 5 entries.",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("tips (-want +got):\n%s", diff)
	}
}

func TestADoorPageSaysOneMinuteInTheSingular(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	f.StoreStub.SeedSetting("unresponsive_minutes", "1", testsupport.DefaultNow)
	k := keypadSite(t, f)
	k.report(nil)
	k.at("2026-01-05T09:00:30Z")

	got := testsupport.ParsePage(k.b.Get("/admin/doors/1").Body).Tips["About Last seen"]

	want := "When the server last heard anything from the controller: a report, a door event, a code check, or its online status. " +
		"A connected controller silent for 1 minute is shown unresponsive."
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("tip (-want +got):\n%s", diff)
	}
}
