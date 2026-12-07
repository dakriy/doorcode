package stats

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/dakriy/doorcode/internal/connector"
	"github.com/dakriy/doorcode/internal/event"
)

const (
	// AttemptGap is the longest pause between two code checks at a door
	// that keeps them in one attempt to get in.
	AttemptGap = time.Minute
	// MinEntries is the fewest entries a door's attempts per entry are
	// ranked or compared on.
	MinEntries = 5
	// BaselineDays is how many days before a span a door's baseline
	// covers.
	BaselineDays = 90
)

// Tally is how getting in went at a door over a span. A run of code
// checks at the door, each at most AttemptGap after the one before, is an
// entry when one of them was allowed, and took one attempt more than the
// checks denied before the first allowed one. Entries counts those runs,
// Attempts what they took together, FirstTry the ones that took one, and
// GaveUp the runs without an allowed check.
type Tally struct {
	Entries  int
	Attempts int
	FirstTry int
	GaveUp   int
}

// PerEntry is the attempts an entry took on average.
func (t Tally) PerEntry() float64 {
	return float64(t.Attempts) / float64(t.Entries)
}

// Enough reports whether t has the MinEntries entries its attempts per
// entry is judged on.
func (t Tally) Enough() bool {
	return t.Entries >= MinEntries
}

// baselineStart is the start of the BaselineDays that end at from, the
// span a door's baseline for a span starting at from covers; days are
// counted in from's location.
func baselineStart(from time.Time) time.Time {
	return from.AddDate(0, 0, -BaselineDays)
}

// tallies is each door's tally of the code checks at or after from and
// before to, by door id, of every door when doorID is zero and otherwise
// of the door whose id is doorID; a door without checks in the span is
// left out.
func (s Service) tallies(ctx context.Context, doorID int64, from, to time.Time) (map[int64]Tally, error) {
	sums, err := s.Store.CodeAttempts(ctx, connector.AttemptRange{
		DoorID: doorID, Type: event.Check, From: from, To: to, Gap: AttemptGap, Allowed: event.Allowed, Denied: event.Denied,
	})
	if err != nil {
		return nil, err
	}
	out := map[int64]Tally{}
	for _, sum := range sums {
		out[sum.DoorID] = Tally{Entries: sum.Entries, Attempts: sum.Attempts, FirstTry: sum.FirstTry, GaveUp: sum.GaveUp}
	}
	return out, nil
}

// talliesWithBaselines is each door's tally of the code checks at or
// after from and before to, and each door's baseline, its tally over the
// BaselineDays before from, both by door id, of the doors tallies counts
// for doorID. Both are read whether or not either read fails.
func (s Service) talliesWithBaselines(ctx context.Context, doorID int64, from, to time.Time) (tallies, baselines map[int64]Tally, err error) {
	tallies, talliesErr := s.tallies(ctx, doorID, from, to)
	baselines, baselinesErr := s.tallies(ctx, doorID, baselineStart(from), from)
	return tallies, baselines, errors.Join(talliesErr, baselinesErr)
}

// AttemptsAt is the tally of the code checks at the door whose id is
// doorID at or after from and before to, and its baseline, its tally over
// the BaselineDays before from.
func (s Service) AttemptsAt(ctx context.Context, doorID int64, from, to time.Time) (tally, baseline Tally, err error) {
	tallies, baselines, err := s.talliesWithBaselines(ctx, doorID, from, to)
	return tallies[doorID], baselines[doorID], err
}

// DoorAttempts is a door's tally over a range and its Baseline, its tally
// over the BaselineDays before the range.
type DoorAttempts struct {
	ID      int64
	Name    string
	Deleted bool
	Tally
	Baseline Tally
}

// attemptsOf is every door of doors with enough entries in tallies, with
// its baseline from baselines, the most attempts per entry first, then
// the most entries, then by name.
func attemptsOf(doors []connector.StoredDoor, tallies, baselines map[int64]Tally) []DoorAttempts {
	out := []DoorAttempts{}
	for _, d := range doors {
		tally := tallies[d.ID]
		if tally.Enough() {
			out = append(out, DoorAttempts{ID: d.ID, Name: d.Name, Deleted: d.DeletedAt != nil, Tally: tally, Baseline: baselines[d.ID]})
		}
	}
	slices.SortStableFunc(out, func(a, b DoorAttempts) int {
		return cmp.Or(morePerEntry(a, b), cmp.Compare(b.Entries, a.Entries), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return out
}

// morePerEntry orders a before b when a's entries took more attempts on
// average. It compares the cross products of attempts and entries, which
// are exact where the means as floats are not.
func morePerEntry(a, b DoorAttempts) int {
	return cmp.Compare(b.Attempts*a.Entries, a.Attempts*b.Entries)
}
