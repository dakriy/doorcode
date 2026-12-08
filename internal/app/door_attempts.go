package app

import (
	"context"
	"strconv"
	"time"

	"github.com/dakriy/doorcode/internal/auth"
	"github.com/dakriy/doorcode/internal/stats"
)

// doorAttempts is how getting in went at a door over a chart range, as
// its page shows it: its attempts per entry and its baseline, each with
// the entries it is the mean of, its entries on the first try, and its
// tries given up.
type doorAttempts struct {
	PerEntry string
	FirstTry int
	GaveUp   int
	Baseline string
}

// attemptsAt is how getting in went at the door whose id is doorID from
// from up to to, nil when viewer may not read the log.
func (a *App) attemptsAt(ctx context.Context, viewer auth.User, doorID int64, from, to time.Time) (*doorAttempts, error) {
	if !viewer.Has(auth.RoleViewLogs) {
		return nil, nil
	}
	tally, baseline, err := a.stats.AttemptsAt(ctx, doorID, from, to)
	return &doorAttempts{PerEntry: overEntries(tally), FirstTry: tally.FirstTry, GaveUp: tally.GaveUp, Baseline: overEntries(baseline)}, err
}

// overEntries is t's attempts per entry, as perEntryText writes it, and
// the entries it is the mean of.
func overEntries(t stats.Tally) string {
	if t.Entries == 1 {
		return perEntryText(t) + " over 1 entry"
	}
	return perEntryText(t) + " over " + strconv.Itoa(t.Entries) + " entries"
}
