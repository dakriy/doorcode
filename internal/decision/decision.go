// Package decision decides whether a code opens a door. The chain, in
// order: the door's rate limit, an expired or deleted user, a keypad
// command, a door commander, an override in force, the door's open mode,
// an access rule, and otherwise no. At is the chain at one instant without
// the rate limit and keypad commands; the keypad's Decide and every view
// of when a user's code works (Public, UserAccess, DoorAccess) are
// built on it.
package decision

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dakriy/doorcode/internal/auth"
	"github.com/dakriy/doorcode/internal/connector"
	"github.com/dakriy/doorcode/internal/event"
	"github.com/dakriy/doorcode/internal/override"
	"github.com/dakriy/doorcode/internal/rule"
	"github.com/dakriy/doorcode/internal/schedule"
	"github.com/dakriy/doorcode/internal/settings"
	"github.com/dakriy/doorcode/internal/timeline"
)

// Store is the part of the store this package uses.
type Store interface {
	connector.UsersStore
	connector.DoorsStore
	connector.SchedulesStore
	connector.ZonesStore
	connector.RulesStore
	connector.OverridesStore
}

// Service decides code checks.
type Service struct {
	Store    Store
	Auth     auth.Service
	Settings settings.Service
	Clock    connector.Clock
	Limits   *Limiter
}

// Verdict is what was decided about a code: whether it opens the door, the
// reason (one of the event package's), the user whose code it is, nil for
// a code nobody has, and the access rule that let them in, zero when none
// did. Command is the keypad command to carry out, nil without one.
type Verdict struct {
	Allow   bool
	Reason  string
	User    *connector.StoredUser
	RuleID  int64
	Command *Command
}

// Denied is v denied for reason, keeping whose code it was.
func (v Verdict) Denied(reason string) Verdict {
	v.Allow, v.Reason, v.RuleID, v.Command = false, reason, 0, nil
	return v
}

func (v Verdict) allowed(reason string) Verdict {
	v.Allow, v.Reason = true, reason
	return v
}

// Decide decides whether digits, a code optionally followed by "*" and a
// keypad command, opens d, which runs with config. The steps follow spec
// section 2 in order: the rate limit and a keypad command here, the rest
// in At.
func (s Service) Decide(ctx context.Context, d connector.StoredDoor, config settings.DoorConfig, digits string) (Verdict, error) {
	now := s.Clock.Now()
	// 1. The door's rate limit, before the code is looked at.
	if !s.Limits.Take(d.ID, config.RateLimitPerMinute, config.RateLimitBurst, now) {
		return Verdict{}.Denied(event.RateLimited), nil
	}
	current, err := s.Settings.Current(ctx)
	if err != nil {
		return Verdict{}, err
	}
	code, command, commanded := strings.Cut(digits, "*")
	v, err := s.holder(ctx, code)
	if err != nil {
		return v, err
	}
	// 3. A keypad command, after step 2.
	if commanded {
		return commandVerdict(v, command, now), nil
	}
	site, err := s.siteOf(ctx, current.Zone)
	if err != nil {
		return v, err
	}
	site.Overrides, err = s.Store.DoorOverrides(ctx, d.ID, now)
	if err != nil {
		return v, err
	}
	return At(v.User, d, site, now), nil
}

// holder is the verdict, still undecided, naming the user whose door code
// is code, or no one when nobody has it.
func (s Service) holder(ctx context.Context, code string) (Verdict, error) {
	hash, err := s.Auth.CodeHash(ctx, code)
	if err != nil {
		return Verdict{}, err
	}
	u, found, err := s.Store.UserByCodeHash(ctx, hash)
	if !found {
		return Verdict{}, err
	}
	return Verdict{User: &u}, err
}

// commandVerdict is v allowed at now to carry out text, a keypad command,
// when the user's account has not ended, they are a door commander, and it
// is a valid one, and denied otherwise.
func commandVerdict(v Verdict, text string, now time.Time) Verdict {
	if ended(v.User, now) {
		return v.Denied(event.Expired)
	}
	if !commands(v.User) {
		return v.Denied(event.NotCommander)
	}
	c, ok := parseCommand(text)
	if !ok {
		return v.Denied(event.BadCommand)
	}
	v.Command = &c
	return v.allowed(event.Commanded)
}

// ended reports whether u, nil for a code nobody has, is a known user
// whose account has ended at now.
func ended(u *connector.StoredUser, now time.Time) bool {
	return u != nil && auth.AccountEnded(*u, now)
}

// commands reports whether u, nil for a code nobody has, is a door
// commander.
func commands(u *connector.StoredUser) bool {
	return u != nil && auth.UserOf(*u).Has(auth.RoleDoorCommander)
}

// Site is what the chain reads besides the code: the site's zones,
// schedules, and access rules, the overrides of the door asked about, and
// the timezone schedules are read in.
type Site struct {
	Zone      *time.Location
	Zones     []connector.StoredZone
	Schedules []connector.StoredSchedule
	Rules     []connector.StoredRule
	Overrides []connector.StoredOverride
}

// siteOf is the Site, without overrides, with schedules read in zone.
func (s Service) siteOf(ctx context.Context, zone *time.Location) (Site, error) {
	zones, err := s.Store.Zones(ctx)
	if err != nil {
		return Site{}, err
	}
	schedules, err := s.Store.Schedules(ctx)
	if err != nil {
		return Site{}, err
	}
	rules, err := s.Store.Rules(ctx)
	return Site{Zone: zone, Zones: zones, Schedules: schedules, Rules: rules}, err
}

// At is the verdict on the code of u, nil for a code nobody has, at d at
// now with site as it is: the steps of spec section 2 after the rate limit,
// keypad commands aside. It is the one answer to whether someone's code
// opens a door at an instant, which the keypad and every view of when a
// code works share.
func At(u *connector.StoredUser, d connector.StoredDoor, site Site, now time.Time) Verdict {
	v := Verdict{User: u}
	// 2. A known user whose account has ended.
	if ended(u, now) {
		return v.Denied(event.Expired)
	}
	// 4. A door commander.
	if commands(u) {
		return v.allowed(event.Commander)
	}
	// 5. A locked, then an open override in force.
	if inForce(site.Overrides, timeline.Locked, now) {
		return v.Denied(event.Locked)
	}
	if inForce(site.Overrides, timeline.Open, now) {
		return v.allowed(event.OpenOverride)
	}
	active := func(id int64) bool { return activeAt(site.Schedules, id, site.Zone, now) }
	// 6. One of the open-mode schedules of the door's zones, for any code.
	if slices.ContainsFunc(timeline.OpenScheduleIDs(d, site.Zones), active) {
		return v.allowed(event.OpenMode)
	}
	// 7. An access rule letting the user in now.
	for _, r := range rule.ReachingFrom(d, groupsOf(u), site.Rules) {
		if active(r.ScheduleID) {
			v.RuleID = r.ID
			return v.allowed(event.AccessRule)
		}
	}
	// 8. Nothing else.
	return v.Denied(event.NoRule)
}

// inForce reports whether one of overrides of kind is in force at now.
func inForce(overrides []connector.StoredOverride, kind string, now time.Time) bool {
	return slices.ContainsFunc(overrides, func(o connector.StoredOverride) bool { return o.Kind == kind && override.Active(o, now) })
}

// activeAt reports whether the schedule among schedules whose id is id is
// active at now, read in zone.
func activeAt(schedules []connector.StoredSchedule, id int64, zone *time.Location, now time.Time) bool {
	i := slices.IndexFunc(schedules, func(sch connector.StoredSchedule) bool { return sch.ID == id })
	return i >= 0 && len(schedule.Expand(schedules[i], zone, now, now.Add(time.Nanosecond))) > 0
}

// groupsOf is the groups of u, none for a code nobody has.
func groupsOf(u *connector.StoredUser) []connector.UserGroup {
	if u == nil {
		return nil
	}
	return u.Groups
}

// The kinds of keypad command besides the overrides, whose kinds are
// timeline.Open and timeline.Locked.
const (
	// Cancel ends the door's overrides in force.
	Cancel = "cancel"
	// Reboot restarts the door's controller.
	Reboot = "reboot"
)

// MaxMinutes is the longest time a keypad command takes, in minutes: a
// day.
const MaxMinutes = 1440

// Command is a keypad command: an override of Kind (timeline.Open or
// timeline.Locked), the end of the door's overrides in force when Kind is
// Cancel, or a restart of the door's controller when Kind is Reboot.
// Minutes is the time given to a command that takes one, in minutes
// whether it was typed in hours or in minutes, and 0 for one that does
// not.
type Command struct {
	Kind    string
	Minutes int
}

// opcode is what the one digit that starts a keypad command says: the
// command's kind, and whether a time follows the digit.
type opcode struct {
	kind  string
	timed bool
}

// opcodes maps the one digit that starts a keypad command to what it
// says. Open and locked overrides take a time; cancel and reboot take
// nothing.
var opcodes = map[string]opcode{
	"0": {kind: Cancel},
	"1": {kind: timeline.Open, timed: true},
	"2": {kind: timeline.Locked, timed: true},
	"9": {kind: Reboot},
}

// parseCommand reads text, what follows the "*" of a keypad entry, as a
// command, and reports whether it is one: a known opcode digit, then a
// time (see duration) when its command takes one and nothing when it does
// not. Its first digit alone says which command it is, so no command is
// the start of another.
func parseCommand(text string) (Command, bool) {
	if text == "" {
		return Command{}, false
	}
	op, known := opcodes[text[:1]]
	argument := text[1:]
	if !op.timed {
		return Command{Kind: op.kind}, known && argument == ""
	}
	minutes, ok := duration(argument)
	return Command{Kind: op.kind, Minutes: minutes}, ok
}

// duration reads argument, the time typed after the opcode of a command
// that takes one, as minutes, and reports whether it is a time: one digit
// is hours, 1 to 9; two or more digits are minutes, leading zeros
// allowed, 1 to MaxMinutes.
func duration(argument string) (int, bool) {
	n, err := strconv.Atoi(argument)
	if err != nil || strings.TrimLeft(argument, "0123456789") != "" {
		return 0, false
	}
	if len(argument) == 1 {
		return n * 60, n >= 1
	}
	return n, n >= 1 && n <= MaxMinutes
}
