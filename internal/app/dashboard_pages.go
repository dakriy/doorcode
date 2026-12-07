package app

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dakriy/doorcode/internal/auth"
	"github.com/dakriy/doorcode/internal/check"
	"github.com/dakriy/doorcode/internal/connector"
	"github.com/dakriy/doorcode/internal/stats"
	"github.com/dakriy/doorcode/internal/telemetry"
)

var dashboardTemplate = shellPage("dashboard.html")

func (a *App) dashboardPageRoutes() []route {
	return []route{pageRoute(http.MethodGet, dashboardPath, administers, a.dashboardPage)}
}

const (
	// listedDoors is how many doors each of the dashboard's door
	// rankings holds.
	listedDoors = 5
	// maxSeries is how many doors a trend chart draws, one color each.
	maxSeries = 8
	// shortHealth is how many doors the dashboard's door table lists
	// unless asked for every door.
	shortHealth = 10
	// heatLevels is how many shades the heatmap has above zero.
	heatLevels = 5
)

// dashboardContent is the dashboard's content: the live counts, the range
// chosen and how to choose another, and each part the viewer's roles
// reach, nil when they reach none.
type dashboardContent struct {
	Counts   []countTile
	Ranges   []rangeLink
	From     string
	To       string
	Problems map[string]string
	Alert    string
	Span     string
	Zone     string
	Activity *activityView
	Health   *healthView
	Versions *versionsView
	// AllDoors is true when the door table lists every door, which the
	// range links and form keep.
	AllDoors bool
}

// Ranged reports whether the page shows a part that follows the range.
func (c dashboardContent) Ranged() bool {
	return c.Activity != nil || c.Health != nil
}

// countTile is one of the live counts: what it counts, how many, where
// they are dealt with, and whether they want attention.
type countTile struct {
	Label  string
	Value  int
	Href   string
	Action string
	Alarm  bool
}

func (a *App) dashboardPage(w http.ResponseWriter, r *http.Request, viewer auth.User) {
	zone, ok := a.siteZone(w, r)
	if !ok {
		return
	}
	now := a.clock.Now()
	q := r.URL.Query()
	content := dashboardContent{From: q.Get("from"), To: q.Get("to"), Zone: zone.String(), AllDoors: q.Get("doors") == "all"}
	chosen, err := chooseRange(r, now, zone)
	if err != nil {
		content.Problems, content.Alert = problemsOf(err), "The range could not be read, so the dashboard shows the last 7 days."
		chosen, _ = stats.Choose(stats.Choice{}, now, zone)
	}
	content.Span = spanText(chosen)
	for _, p := range stats.Presets {
		href := dashboardPath + "?range=" + p.Name
		if content.AllDoors {
			href += "&doors=all"
		}
		content.Ranges = append(content.Ranges, rangeLink{Label: p.Label, Href: href, Current: p.Name == chosen.Preset})
	}
	if err := a.fillDashboard(r, viewer, &content, chosen, zone); err != nil {
		a.pageError(w, r, err)
		return
	}
	a.render(w, r, http.StatusOK, dashboardTemplate, "Dashboard", &viewer, content)
}

// problemsOf is each field's problem in err.
func problemsOf(err error) map[string]string {
	var problems check.Problems
	errors.As(err, &problems)
	return problems.ByField()
}

// spanText is the days r spans, as the dashboard writes them.
func spanText(r stats.Range) string {
	if r.Days() == 1 {
		return r.First.Format("Mon " + longDateLayout)
	}
	return r.First.Format(longDateLayout) + " – " + r.Last.Format(longDateLayout)
}

// fillDashboard fills in the parts of content viewer's roles reach over
// chosen, read in zone.
func (a *App) fillDashboard(r *http.Request, viewer auth.User, content *dashboardContent, chosen stats.Range, zone *time.Location) error {
	ctx := r.Context()
	if holds(viewer, runsFirmware) {
		versions, err := a.stats.Versions(ctx)
		if err != nil {
			return err
		}
		content.Versions = versionsViewOf(versions)
	}
	if holds(viewer, readsLog) {
		entries, err := a.stats.Entries(ctx, chosen, zone)
		if err != nil {
			return err
		}
		content.Activity = activityOf(entries, chosen)
	}
	if holds(viewer, opensDoors) {
		health, err := a.stats.Health(ctx, chosen, a.clock.Now(), zone)
		if err != nil {
			return err
		}
		content.Health = healthViewOf(health, chosen, zone, content.AllDoors, r.URL.Query())
	}
	counts, err := a.liveCounts(ctx, viewer)
	content.Counts = countTiles(counts)
	return err
}

// countTiles is each count of counts the viewer may see, as a tile.
func countTiles(counts liveCounts) []countTile {
	var tiles []countTile
	add := func(n *int, label, href, action string, alarm bool) {
		if n != nil {
			tiles = append(tiles, countTile{Label: label, Value: *n, Href: href, Action: action, Alarm: alarm && *n > 0})
		}
	}
	add(counts.OpenRequests, "Open requests", "/admin/requests", "Answer requests", false)
	add(counts.DoorsOpen, "Doors open", "/admin/doors", "See the doors", false)
	add(counts.UnresponsiveDoors, "Unresponsive doors", "/admin/doors", "See the doors", true)
	add(counts.PendingEnrollments, "Pending enrollments", "/admin/enrollments", "Approve controllers", false)
	add(counts.PendingUpdates, "Pending updates", "/admin/firmware", "See the rollout", false)
	return tiles
}

// activityView is the entries of a range, as the dashboard shows them.
type activityView struct {
	Total   int
	Allowed int
	Denied  int
	Users   int
	// Share is the share of entries allowed, empty without entries.
	Share    string
	Days     columnChart
	DayRows  []dayRow
	Heat     heatmap
	Attempts attemptTable
	Busiest  doorRanking
	Quietest doorRanking
}

// doorRanking is a list of doors ranked by their entries: its name, what
// it lists, its doors, and what it says without any.
type doorRanking struct {
	Label string
	About string
	Doors []doorBar
	Empty string
}

// barTable is a table labelled Label of rows naming Name with values in
// Unit, drawn as bars colored by Class, and what it says without rows.
type barTable struct {
	Label string
	Name  string
	Unit  string
	Class string
	Rows  []barRow
	Empty string
}

// dayRow is one day's entries, as the table under the chart lists them.
type dayRow struct {
	Day     string
	Allowed int
	Denied  int
	Total   int
}

// barRow is one row of a table that draws its value as a bar Percent of
// the widest.
type barRow struct {
	Label   string
	Value   int
	Percent int
}

// doorBar is a door's entries, drawn as a bar Percent of the busiest's.
type doorBar struct {
	ID      int64
	Name    string
	Deleted bool
	Allowed int
	Denied  int
	Total   int
	Percent int
}

// attemptRow is a door's attempts per entry and its baseline, each to two
// decimals or a dash when too few entries back it, the entries the first
// is the mean of, and the tries given up.
type attemptRow struct {
	ID       int64
	Name     string
	Deleted  bool
	PerEntry string
	Baseline string
	Entries  int
	GaveUp   int
}

// attemptTable is the doors whose entries took the most attempts, what
// the figures mean, and what the table says without doors.
type attemptTable struct {
	About string
	Rows  []attemptRow
	Empty string
}

// noFigure stands in for a mean too few entries back.
const noFigure = "—"

// attemptsText says what the attempts figure labelled figure and its
// baseline mean: how a door's code checks make tries, entries, and
// attempts, and the span a baseline covers.
func attemptsText(figure string) string {
	return figure + " is how many codes an entry took on average. A door's codes entered no more than " +
		strconv.FormatFloat(stats.AttemptGap.Seconds(), 'f', -1, 64) + " seconds apart are one try: an entry when a code was allowed, " +
		"taking one attempt plus the codes denied before that one, and given up when none was. Baseline is the same figure over the " +
		strconv.Itoa(stats.BaselineDays) + " days before this range."
}

// perEntryText is t's attempts per entry to two decimals, or noFigure
// when t has too few entries to judge.
func perEntryText(t stats.Tally) string {
	perEntry := perEntryOf(t)
	if perEntry == nil {
		return noFigure
	}
	return strconv.FormatFloat(*perEntry, 'f', 2, 64)
}

// attemptTableOf is the first listedDoors of doors as a table.
func attemptTableOf(doors []stats.DoorAttempts) attemptTable {
	least := strconv.Itoa(stats.MinEntries)
	table := attemptTable{
		About: attemptsText("Attempts") + " A door far above its own baseline may have a failing keypad; " +
			"one that is always high just has users who fumble their codes. Only doors with at least " + least + " entries in this range " +
			"are listed, and a baseline over fewer than " + least + " entries shows " + noFigure + ". Wrong codes from people who do not know " +
			"a code count too, since a denied code is not tied to anyone.",
		Rows: []attemptRow{}, Empty: "No door had " + least + " entries in this range.",
	}
	for _, d := range doors[:min(listedDoors, len(doors))] {
		table.Rows = append(table.Rows, attemptRow{
			ID: d.ID, Name: d.Name, Deleted: d.Deleted, PerEntry: perEntryText(d.Tally), Baseline: perEntryText(d.Baseline), Entries: d.Entries, GaveUp: d.GaveUp,
		})
	}
	return table
}

func activityOf(e stats.Entries, chosen stats.Range) *activityView {
	view := &activityView{
		Total: e.Total(), Allowed: e.Allowed, Denied: e.Denied, Users: e.Users,
		Days: columnsOf(e.Days, chosen), Heat: heatmapOf(e), Attempts: attemptTableOf(e.Attempts),
	}
	if view.Total > 0 {
		view.Share = percentText(float64(e.Allowed)/float64(view.Total)) + " allowed"
	}
	for _, d := range e.Days {
		view.DayRows = append(view.DayRows, dayRow{Day: d.Date.Format(dayLayout), Allowed: d.Allowed, Denied: d.Denied, Total: d.Total()})
	}
	busiest, quietEmpty := 0, "No doors yet."
	if len(e.Doors) > 0 {
		busiest, quietEmpty = e.Doors[0].Total(), "Every door is among the most active."
	}
	view.Busiest = doorRanking{Label: "Most active doors", About: "The doors with the most entries.", Doors: doorBars(e.Busiest(listedDoors), busiest), Empty: "No doors yet."}
	view.Quietest = doorRanking{
		Label: "Least active doors", About: "The doors with the fewest entries, the quietest first.", Doors: doorBars(e.Quietest(listedDoors), busiest), Empty: quietEmpty,
	}
	return view
}

func doorBars(doors []stats.DoorEntries, busiest int) []doorBar {
	out := []doorBar{}
	for _, d := range doors {
		out = append(out, doorBar{ID: d.ID, Name: d.Name, Deleted: d.Deleted, Allowed: d.Allowed, Denied: d.Denied, Total: d.Total(), Percent: share(d.Total(), busiest)})
	}
	return out
}

// share is n as a whole percentage of of, zero when of is.
func share(n, of int) int {
	if of == 0 {
		return 0
	}
	return n * 100 / of
}

// percentText is a share from 0 to 1 as a percentage to a tenth.
func percentText(fraction float64) string {
	return strconv.FormatFloat(math.Round(fraction*1000)/10, 'f', -1, 64) + "%"
}

// The plot of a column chart, in the units of its view box: its width,
// its height, and how far below the top it starts.
const (
	columnsWidth  = 600
	columnsHeight = 150
	columnsTop    = 10
	// maxColumn is the widest a column is drawn, and columnGap the gap
	// between a day's allowed and denied entries.
	maxColumn = 24
	columnGap = 2
)

// columnChart is the entries of every day of a range as stacked columns:
// what it shows, each day's column, the scale's marks, and the first and
// last day.
type columnChart struct {
	Label   string
	Columns []column
	Ticks   []mark
	Start   string
	End     string
	Empty   string
}

// column is one day's column: its left edge and width, and the top and
// height of its allowed and denied parts, with a title naming them.
type column struct {
	X, W               string
	AllowedY, AllowedH string
	DeniedY, DeniedH   string
	Title              string
}

// mark is a label on a chart's scale: where it is drawn, along the
// scale, and what it says.
type mark struct {
	At   string
	Text string
}

// columnsOf is the column chart of days, the days of chosen.
func columnsOf(days []stats.Day, chosen stats.Range) columnChart {
	chart := columnChart{
		Label: "Entries per day, " + spanText(chosen), Start: days[0].Date.Format(dayLayout), End: days[len(days)-1].Date.Format(dayLayout),
		Empty: "No codes were entered at the doors in this range.",
	}
	highest := 0
	for _, d := range days {
		highest = max(highest, d.Total())
	}
	if highest == 0 {
		return chart
	}
	top := niceCeiling(highest)
	baseline := float64(columnsTop + columnsHeight)
	chart.Ticks = []mark{{At: coordinate(columnsTop), Text: strconv.Itoa(top)}, {At: coordinate(baseline), Text: "0"}}
	slot := float64(columnsWidth) / float64(len(days))
	width := math.Min(maxColumn, slot*0.6)
	for i, d := range days {
		allowed := float64(d.Allowed) / float64(top) * columnsHeight
		denied := float64(d.Denied) / float64(top) * columnsHeight
		deniedBottom := baseline - allowed
		if d.Allowed > 0 && d.Denied > 0 {
			deniedBottom -= columnGap
		}
		chart.Columns = append(chart.Columns, column{
			X: coordinate(float64(i)*slot + (slot-width)/2), W: coordinate(width),
			AllowedY: coordinate(baseline - allowed), AllowedH: coordinate(allowed),
			DeniedY: coordinate(deniedBottom - denied), DeniedH: coordinate(denied),
			Title: fmt.Sprintf("%s: %d allowed, %d denied", d.Date.Format(dayLayout), d.Allowed, d.Denied),
		})
	}
	return chart
}

// The layout of the heatmap, in the units of its view box: where the
// cells start, and each cell's size with the gap after it.
const (
	heatLeft   = 40
	heatTop    = 20
	heatWidth  = 25
	heatHeight = 24
)

// heatmap is the entries of each hour of each weekday, as shaded cells
// with each weekday's total, and the same figures as a table.
type heatmap struct {
	Rows []heatRow
	// Totals is each hour's entries over every weekday.
	Totals []int
	Total  int
}

// heatRow is one weekday's row of cells.
type heatRow struct {
	Day    string
	Y      string
	Cells  []heatCell
	Counts []int
	Total  int
}

// heatCell is one hour's cell: where it is drawn, its shade from 0 (no
// entries) to heatLevels, and a title naming it.
type heatCell struct {
	X     string
	Level int
	Title string
}

// heatmapOf is the heatmap of e's entries by weekday and hour.
func heatmapOf(e stats.Entries) heatmap {
	busiest := 0
	for _, d := range e.Weekdays {
		for _, n := range d.Hours {
			busiest = max(busiest, n)
		}
	}
	h := heatmap{Totals: e.Hours[:], Total: e.Total()}
	for i, d := range e.Weekdays {
		y := float64(heatTop + i*heatHeight)
		row := heatRow{Day: d.Day.String()[:3], Y: coordinate(y), Counts: d.Hours[:], Total: d.Total}
		for hour, n := range d.Hours {
			row.Cells = append(row.Cells, heatCell{
				X: coordinate(float64(heatLeft + hour*heatWidth)), Level: heatLevel(n, busiest),
				Title: fmt.Sprintf("%s %s–%s: %d", row.Day, hourText(hour), hourText(hour+1), n),
			})
		}
		h.Rows = append(h.Rows, row)
	}
	return h
}

// heatLevel is the shade of a cell of n entries when the busiest has
// busiest: 0 for none, else up to heatLevels for the busiest.
func heatLevel(n, busiest int) int {
	if n == 0 {
		return 0
	}
	return (n*heatLevels + busiest - 1) / busiest
}

// hourText is the start of an hour of the day, such as 09:00.
func hourText(hour int) string {
	return fmt.Sprintf("%02d:00", hour%24)
}

// healthView is the doors' uptime and telemetry over a range: a summary
// of every door's state now, the rows of the doors listed, worst first,
// the link to the other length of the list when there are more doors than
// the short one holds, and the trend charts of the first doors by id.
type healthView struct {
	Summary string
	Rows    []healthRow
	Other   *rangeLink
	Charts  []chartView
	Legend  []legendEntry
	// More is how many doors the charts leave out, past maxSeries.
	More int
	Unit string
}

// healthRow is one door's state, uptime, and telemetry, as the table
// lists them.
type healthRow struct {
	ID       int64
	Name     string
	State    string
	Uptime   string
	Reported string
	Opens    int
	Signal   string
	Latency  string
}

// doorStates is the states a door's controller can be in now, in the
// order the dashboard lists them: those that need attention first.
var doorStates = []string{"Offline", telemetry.BadgeUnresponsive, "Online"}

// stateOf is the state d's controller is in now.
func stateOf(d stats.DoorHealth) string {
	if !d.Online {
		return "Offline"
	}
	if d.Unresponsive {
		return telemetry.BadgeUnresponsive
	}
	return "Online"
}

// worstFirst is h's doors, those offline first, then those unresponsive,
// then the rest, each by uptime, lowest first, then by mean latency,
// highest first and those without one last, and then by name.
func worstFirst(h stats.Health) []stats.DoorHealth {
	doors := slices.Clone(h.Doors)
	slices.SortStableFunc(doors, func(a, b stats.DoorHealth) int {
		return cmp.Or(
			cmp.Compare(slices.Index(doorStates, stateOf(a)), slices.Index(doorStates, stateOf(b))),
			cmp.Compare(a.Hours, b.Hours),
			slowerFirst(a.Latency, b.Latency),
			strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
		)
	})
	return doors
}

// slowerFirst orders latencies highest first, an unmeasured one, nil,
// after every measured one.
func slowerFirst(a, b *float64) int {
	if a == nil || b == nil {
		return cmp.Compare(boolRank(a == nil), boolRank(b == nil))
	}
	return cmp.Compare(*b, *a)
}

// boolRank is 1 for true and 0 for false, to order by a condition.
func boolRank(v bool) int {
	if v {
		return 1
	}
	return 0
}

// healthSummary counts doors by their state now, as in "3 doors: 2
// online, 1 offline".
func healthSummary(doors []stats.DoorHealth) string {
	counts := map[string]int{}
	for _, d := range doors {
		counts[stateOf(d)]++
	}
	var parts []string
	for _, state := range []string{"Online", "Offline", telemetry.BadgeUnresponsive} {
		if counts[state] > 0 {
			parts = append(parts, strconv.Itoa(counts[state])+" "+strings.ToLower(state))
		}
	}
	return doorsText(len(doors)) + ": " + strings.Join(parts, ", ")
}

// healthViewOf is h over chosen in zone, listing every door when all is
// true and else the shortHealth doors most in need of attention, with
// query the dashboard's address's query.
func healthViewOf(h stats.Health, chosen stats.Range, zone *time.Location, all bool, query url.Values) *healthView {
	view := &healthView{Unit: map[string]string{connector.ByHour: "hour", connector.ByDay: "day"}[h.Unit], Summary: healthSummary(h.Doors)}
	doors := worstFirst(h)
	if len(doors) > shortHealth {
		view.Other = otherHealthLink(len(doors), all, query)
	}
	for i, d := range doors {
		if all || i < shortHealth {
			view.Rows = append(view.Rows, healthRowOf(h, d))
		}
	}
	view.Charts, view.Legend, view.More = healthCharts(h.Doors, chosen, zone)
	return view
}

// otherHealthLink is the link from the dashboard listing every one of n
// doors, when all is true, or the short list, to the other, keeping the
// rest of query.
func otherHealthLink(n int, all bool, query url.Values) *rangeLink {
	other := url.Values{}
	for key, values := range query {
		other[key] = values
	}
	if all {
		other.Del("doors")
		return &rangeLink{Label: "Show the " + strconv.Itoa(shortHealth) + " doors most in need of attention", Href: dashboardURL(other)}
	}
	other.Set("doors", "all")
	return &rangeLink{Label: "Show all " + strconv.Itoa(n) + " doors", Href: dashboardURL(other)}
}

// dashboardURL is the dashboard's address with query, at its doors.
func dashboardURL(query url.Values) string {
	address := dashboardPath
	if len(query) > 0 {
		address += "?" + query.Encode()
	}
	return address + "#health-heading"
}

// healthCharts are the signal and latency trends of the first maxSeries
// of doors, their legend, and how many doors they leave out.
func healthCharts(doors []stats.DoorHealth, chosen stats.Range, zone *time.Location) ([]chartView, []legendEntry, int) {
	frame := chartFrame{from: chosen.From, to: chosen.To, zone: zone, over: "by door, " + spanText(chosen), during: "in this range", palette: true}
	var signal, latency [][]point
	var names []string
	for _, d := range doors[:min(len(doors), maxSeries)] {
		names = append(names, d.Name)
		var s, l []point
		for _, t := range d.Trend {
			s = append(s, point{t.Start, t.Signal})
			if t.Latency != nil {
				l = append(l, point{t.Start, *t.Latency})
			}
		}
		signal, latency = append(signal, s), append(latency, l)
	}
	charts := []chartView{frame.chart("Signal", "dBm", signal...), frame.chart("Latency", "ms", latency...)}
	return charts, legend(names), max(0, len(doors)-maxSeries)
}

func healthRowOf(h stats.Health, d stats.DoorHealth) healthRow {
	row := healthRow{ID: d.ID, Name: d.Name, State: stateOf(d), Uptime: "No hour has ended yet", Reported: fmt.Sprintf("%d of %d hours", d.Hours, h.Hours), Opens: d.Opens,
		Signal: notReported, Latency: notReported}
	if uptime, ok := h.Uptime(d); ok {
		row.Uptime = percentText(uptime)
	}
	if d.Signal != nil {
		row.Signal, row.Latency = valueText(*d.Signal, "dBm"), noLatency
	}
	if d.Latency != nil {
		row.Latency = valueText(*d.Latency, "ms")
	}
	return row
}

// versionsView is how many doors run each firmware version.
type versionsView struct {
	Rows []barRow
}

func versionsViewOf(versions []connector.StoredVersionCount) *versionsView {
	view := &versionsView{Rows: []barRow{}}
	for _, v := range versions {
		view.Rows = append(view.Rows, barRow{Label: firmwareText(v.Version), Value: v.Doors, Percent: share(v.Doors, versions[0].Doors)})
	}
	return view
}
