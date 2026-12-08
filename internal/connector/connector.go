// Package connector declares every interface through which application code
// reaches the outside world, and the factory that supplies them.
package connector

import (
	"context"
	"errors"
	"net/netip"
	"time"
)

// Clock reports the current time and says when a time has come.
type Clock interface {
	Now() time.Time
	// Alarm returns a channel that receives once the clock reaches at, at
	// once when it has already.
	Alarm(at time.Time) <-chan time.Time
}

// Entropy supplies unpredictable bytes.
type Entropy interface {
	Bytes(n int) []byte
}

// Environment looks up variables the process was started with.
type Environment interface {
	Lookup(name string) (value string, ok bool)
}

// TimeZones looks time zones up in the tz database.
type TimeZones interface {
	// Zone returns the zone the tz database names name, such as
	// "Europe/Berlin", or an error when it has no such zone.
	Zone(name string) (*time.Location, error)
	// List returns the name of every zone the tz database has, in
	// ascending byte order.
	List() []string
}

// Resolver looks host names up in the DNS.
type Resolver interface {
	// Addresses returns the IP addresses name resolves to, or an error
	// when it resolves to none or cannot be looked up.
	Addresses(ctx context.Context, name string) ([]netip.Addr, error)
}

// Field is one key and value attached to a log line.
type Field struct {
	Key   string
	Value string
}

// Log writes operator-facing log lines.
type Log interface {
	Info(msg string, fields ...Field)
	Error(msg string, fields ...Field)
}

// StoredSetting is a setting value as the store holds it.
type StoredSetting struct {
	Value     string
	UpdatedAt time.Time
}

// SettingsStore holds the settings aggregate: values keyed by setting key,
// and the site-wide parameters the application fixes once.
type SettingsStore interface {
	// Settings returns every stored setting keyed by setting key.
	Settings(ctx context.Context) (map[string]StoredSetting, error)
	// PutSetting stores value under key, recording when it was written.
	PutSetting(ctx context.Context, key, value string, at time.Time) error
	// AddSetting stores value under key, recording when it was written,
	// unless a value is stored there already, and returns the value
	// stored.
	AddSetting(ctx context.Context, key, value string, at time.Time) (string, error)
	// CodeHashing stores candidate as the site's door code hashing
	// parameters unless some are stored already, and returns the stored
	// ones.
	CodeHashing(ctx context.Context, candidate string) (string, error)
	// SiteImage returns the site's picture of kind, and whether one is
	// stored.
	SiteImage(ctx context.Context, kind ImageKind) (StoredImage, bool, error)
	// SiteImageStoredAt returns when the site's picture of kind was
	// stored, without reading the picture, and whether one is stored.
	SiteImageStoredAt(ctx context.Context, kind ImageKind) (time.Time, bool, error)
	// PutSiteImage stores image as the site's picture of kind, replacing
	// any stored before.
	PutSiteImage(ctx context.Context, kind ImageKind, image StoredImage) error
	// RemoveSiteImage removes the site's picture of kind, and reports
	// whether one was stored.
	RemoveSiteImage(ctx context.Context, kind ImageKind) (bool, error)
}

// ImageKind names a picture the site keeps at most one of.
type ImageKind string

// The pictures the site keeps at most one of.
const (
	// SignInImage is the picture the sign-in page shows.
	SignInImage ImageKind = "sign_in"
	// LogoImage is the site's logo.
	LogoImage ImageKind = "logo"
	// FaviconImage is the site's favicon.
	FaviconImage ImageKind = "favicon"
)

// StoredImage is a picture the site shows as the store holds it: its
// encoded data and when it was stored.
type StoredImage struct {
	Data      []byte
	UpdatedAt time.Time
}

// StoredUser is a user as the store holds it. Nil pointers are absent
// values: no user id, no local password, no door code, no expiry, not
// deleted. Groups are the groups the user is a member of, ordered by name;
// the store fills them when it returns a user and ignores them when it
// stores one.
type StoredUser struct {
	ID           int64
	Email        string
	UserID       *string
	FirstName    string
	LastName     string
	DisplayName  string
	PasswordHash *string
	CodeHash     *string
	ExpiresAt    *time.Time
	DeletedAt    *time.Time
	CreatedAt    time.Time
	Groups       []UserGroup
}

// UserGroup is a group as one of its members sees it.
type UserGroup struct {
	ID    int64
	Slug  string
	Name  string
	Roles []string
}

// UserQuery selects a page of users. Search keeps the users whose email,
// user id when they have one, first name, last name, and display name,
// joined by single spaces, contain it ignoring case; an empty Search keeps
// every user. Deleted selects the
// deleted users instead of the others. Expiry keeps users by whether their
// account has expired at Now. The page skips Offset users and holds at most
// Limit.
type UserQuery struct {
	Search  string
	Deleted bool
	Expiry  UserExpiry
	Now     time.Time
	Offset  int
	Limit   int
}

// UserExpiry selects users by whether their account has expired at a
// UserQuery's Now: an account whose ExpiresAt is at or before Now has
// expired, and one with no ExpiresAt never expires.
type UserExpiry int

const (
	// AnyExpiry keeps users whether or not their account has expired.
	AnyExpiry UserExpiry = iota
	// Unexpired keeps the users whose account has not expired.
	Unexpired
	// Expired keeps the users whose account has expired.
	Expired
)

// UsersStore holds the users aggregate. Users are never removed; a deleted
// user carries DeletedAt.
type UsersStore interface {
	// CreateFirstUser stores u, ignoring u.ID, as a member of the group
	// whose slug is groupSlug if there is one, only when no user exists at
	// all, deleted ones included. It reports whether it stored u.
	CreateFirstUser(ctx context.Context, u StoredUser, groupSlug string) (bool, error)
	// CreateUser stores u, ignoring u.ID, as a member of the groups whose
	// ids are groupIDs, and returns the id it was given.
	CreateUser(ctx context.Context, u StoredUser, groupIDs []int64) (int64, error)
	// User returns the user whose id is id, and whether there is one.
	User(ctx context.Context, id int64) (StoredUser, bool, error)
	// UserByEmail returns the user whose email is exactly email, and whether
	// there is one.
	UserByEmail(ctx context.Context, email string) (StoredUser, bool, error)
	// UserByUserID returns the user whose user id is exactly userID, and
	// whether there is one.
	UserByUserID(ctx context.Context, userID string) (StoredUser, bool, error)
	// UserByCodeHash returns the user whose door code hash is exactly hash,
	// and whether there is one.
	UserByCodeHash(ctx context.Context, hash string) (StoredUser, bool, error)
	// Users returns the page of users q selects, ordered by display name
	// compared byte by byte after lowercasing and then by id, and how many
	// users q selects on every page together.
	Users(ctx context.Context, q UserQuery) ([]StoredUser, int, error)
	// UpdateUser stores u's email, user id, names, and expiry over the user
	// whose id is u.ID, and reports whether there is one.
	UpdateUser(ctx context.Context, u StoredUser) (bool, error)
	// SetUserDeleted stores at as the deletion time of the user whose id is
	// id, nil restoring them, and reports whether there is one.
	SetUserDeleted(ctx context.Context, id int64, at *time.Time) (bool, error)
	// PurgeUser removes the user whose id is id for good, deleted or not,
	// with their sessions, API tokens, memberships, access requests, and
	// the events that name them, and reports whether there was one. It
	// refuses a user firmware or an override still names as its uploader
	// or creator.
	PurgeUser(ctx context.Context, id int64) (bool, error)
	// SetCodeHash stores hash as the door code hash of the user whose id is
	// id, nil removing the code, and reports whether there is one.
	SetCodeHash(ctx context.Context, id int64, hash *string) (bool, error)
	// SetPasswordHash stores hash as the local password hash of the user
	// whose id is id, nil removing the password, and reports whether there
	// is one.
	SetPasswordHash(ctx context.Context, id int64, hash *string) (bool, error)
}

// StoredGroup is a group as the store holds it. MemberCount is how many
// users are members; the store fills it when it returns a group and ignores
// it when it stores one.
type StoredGroup struct {
	ID                 int64
	Slug               string
	Name               string
	Description        string
	Roles              []string
	PreassignedUserIDs []string
	MemberCount        int
}

// GroupsStore holds the groups aggregate and its memberships.
type GroupsStore interface {
	// Groups returns every group, ordered by name compared byte by byte
	// after lowercasing and then by id.
	Groups(ctx context.Context) ([]StoredGroup, error)
	// Group returns the group whose id is id, and whether there is one.
	Group(ctx context.Context, id int64) (StoredGroup, bool, error)
	// GroupBySlug returns the group whose slug is exactly slug, and whether
	// there is one.
	GroupBySlug(ctx context.Context, slug string) (StoredGroup, bool, error)
	// CreateGroup stores g, ignoring g.ID, and returns the id it was given.
	CreateGroup(ctx context.Context, g StoredGroup) (int64, error)
	// UpdateGroup stores g over the group whose id is g.ID, and reports
	// whether there is one.
	UpdateGroup(ctx context.Context, g StoredGroup) (bool, error)
	// DeleteGroup removes the group whose id is id, its memberships, and its
	// access rules, and reports whether there was one.
	DeleteGroup(ctx context.Context, id int64) (bool, error)
	// GroupMembers returns the members of the group whose id is id, in the
	// order Users uses.
	GroupMembers(ctx context.Context, id int64) ([]StoredUser, error)
	// AddMember makes the user whose id is userID a member of the group
	// whose id is groupID; adding a member again changes nothing.
	AddMember(ctx context.Context, groupID, userID int64) error
	// RemoveMember ends the membership of the user whose id is userID in
	// the group whose id is groupID, and reports whether there was one.
	RemoveMember(ctx context.Context, groupID, userID int64) (bool, error)
	// Preassign adds userID to the end of the pre-assigned user ids of the
	// group whose id is groupID; adding one it holds already changes
	// nothing, and so does naming a group there is not.
	Preassign(ctx context.Context, groupID int64, userID string) error
	// RemovePreassigned takes userID off the pre-assigned user ids of the
	// group whose id is groupID; removing one it does not hold changes
	// nothing, and so does naming a group there is not.
	RemovePreassigned(ctx context.Context, groupID int64, userID string) error
}

// StoredSession is a sign-in session as the store holds it. The store keeps
// only a hash of the token the browser holds.
type StoredSession struct {
	TokenHash []byte
	UserID    int64
	CreatedAt time.Time
	ExpiresAt time.Time
	// ViaIdentity says the session began with a sign-in at the identity
	// provider rather than with a password.
	ViaIdentity bool
}

// SessionsStore holds the sessions aggregate.
type SessionsStore interface {
	// CreateSession stores s.
	CreateSession(ctx context.Context, s StoredSession) error
	// SessionUser returns the session whose token hash is tokenHash, the user
	// it belongs to, and whether there is one.
	SessionUser(ctx context.Context, tokenHash []byte) (StoredSession, StoredUser, bool, error)
	// DeleteSession removes the session whose token hash is tokenHash, if any.
	DeleteSession(ctx context.Context, tokenHash []byte) error
	// DeleteExpiredSessions removes every session that expires at or
	// before now, and returns how many it removed.
	DeleteExpiredSessions(ctx context.Context, now time.Time) (int, error)
	// DeleteUserSessions removes every session of the user whose id is
	// userID, and returns how many it removed.
	DeleteUserSessions(ctx context.Context, userID int64) (int, error)
}

// StoredToken is a personal API token as the store holds it. The store keeps
// only a hash of the secret the owner holds. A nil ExpiresAt never expires.
type StoredToken struct {
	ID        int64
	UserID    int64
	Name      string
	TokenHash []byte
	CreatedAt time.Time
	ExpiresAt *time.Time
}

// TokensStore holds the personal API tokens aggregate. A revoked token is
// removed.
type TokensStore interface {
	// CreateToken stores t, ignoring t.ID, and returns the id it was given.
	CreateToken(ctx context.Context, t StoredToken) (int64, error)
	// UserTokens returns every token of the user whose id is userID, oldest
	// first.
	UserTokens(ctx context.Context, userID int64) ([]StoredToken, error)
	// TokenUser returns the token whose hash is tokenHash, the user it
	// belongs to, and whether there is one.
	TokenUser(ctx context.Context, tokenHash []byte) (StoredToken, StoredUser, bool, error)
	// DeleteToken removes the token with id that belongs to the user whose
	// id is userID, and reports whether there was one.
	DeleteToken(ctx context.Context, userID, id int64) (bool, error)
}

// StoredWindow is one weekly window of a schedule. It opens on each of
// Days at Start minutes after midnight and closes End minutes after
// midnight, on the same day when End is after Start and on the next day
// otherwise.
type StoredWindow struct {
	Days  []time.Weekday
	Start int
	End   int
}

// StoredExclusion is a range of days on which a schedule's windows do not
// open, from First to Last, both included; Last is never before First. A
// single day is a range whose First and Last are the same.
type StoredExclusion struct {
	First time.Time
	Last  time.Time
}

// StoredSchedule is a schedule as the store holds it. Dates are midnight
// UTC on the day they name. Nil StartsOn and EndsOn leave the schedule
// unbounded on that side. Windows and Excluded are in the order they were
// stored. Builtin marks the seeded Always schedule; the store sets it only
// when seeding and ignores it when it stores one.
type StoredSchedule struct {
	ID       int64
	Name     string
	StartsOn *time.Time
	EndsOn   *time.Time
	Windows  []StoredWindow
	Excluded []StoredExclusion
	Builtin  bool
}

// SchedulesStore holds the schedules aggregate. Schedule names are unique
// ignoring case.
type SchedulesStore interface {
	// Schedules returns every schedule, ordered by name compared byte by
	// byte after lowercasing and then by id.
	Schedules(ctx context.Context) ([]StoredSchedule, error)
	// Schedule returns the schedule whose id is id, and whether there is
	// one.
	Schedule(ctx context.Context, id int64) (StoredSchedule, bool, error)
	// CreateSchedule stores s, ignoring s.ID, and returns the id it was
	// given.
	CreateSchedule(ctx context.Context, s StoredSchedule) (int64, error)
	// UpdateSchedule stores s over the schedule whose id is s.ID, replacing
	// its windows and exclusions, and reports whether there is one.
	UpdateSchedule(ctx context.Context, s StoredSchedule) (bool, error)
	// DeleteSchedule removes the schedule whose id is id, and reports
	// whether there was one. Zones stop being in open mode during it. It
	// refuses a schedule an access rule uses.
	DeleteSchedule(ctx context.Context, id int64) (bool, error)
}

// StoredController is the controller enrolled as a door: its hardware id,
// whether it is connected to the broker, and what it last told of itself
// and its door.
type StoredController struct {
	HardwareID string
	Online     bool
	StoredDoorState
}

// StoredDoorState is what a door's controller last told of itself and its
// door: its firmware version and signal strength (in dBm), and when the
// server last heard from it. DoorState is "open" or "closed" as the
// controller last said, empty until it has; OpenedAt is when the door
// opened, nil unless it is open; HeldOpen is whether it has been logged as
// held open since then or since the latest open span of its timeline
// ended, and is false while one holds it open. Unresponsive marks a
// controller the server has not heard from for too long. Telemetry is its
// latest report, nil until its first. ConfigMismatchSince is when its
// reports began naming a configuration other than the one the door was
// last sent, nil while they do not. ConfigStarts is how often it said it
// started since the configuration the door was last sent went out with no
// report naming that configuration since, the first of them at
// ConfigStartsSince; 0 and nil while there are none.
// ConfigRevertedDigest is the digest of the configuration it last said it
// gave up, at ConfigRevertedAt, empty and nil until it has.
type StoredDoorState struct {
	FirmwareVersion      string
	Signal               int
	LastSeenAt           time.Time
	DoorState            string
	OpenedAt             *time.Time
	HeldOpen             bool
	Unresponsive         bool
	Telemetry            *StoredTelemetry
	ConfigMismatchSince  *time.Time
	ConfigStarts         int
	ConfigStartsSince    *time.Time
	ConfigRevertedDigest string
	ConfigRevertedAt     *time.Time
}

// StoredTelemetry is one report of a door's controller, received at At:
// its signal strength in dBm, its latency in milliseconds (the round
// trip of its report before, from handing it to its MQTT client until the
// broker acknowledged it, on its own clock; nil when it had none to
// give), how long it has run in seconds, its free memory in bytes,
// its firmware version, whether the door was open, where it sat in the
// site's mesh: its layer (0 when it reached the access point itself), the
// hardware id of the controller it hopped through, and how many
// controllers hopped through it, what it counted since its report before
// (StoredCounts), the Wi-Fi link it had, the digest of the configuration
// it ran, empty when it reported none, and the counts it reported, each a
// total since it started (Totals).
type StoredTelemetry struct {
	At              time.Time
	Signal          int
	LatencyMS       *int
	UptimeS         int64
	FreeBytes       int64
	FirmwareVersion string
	DoorOpen        bool
	MeshLayer       int
	MeshParent      string
	MeshChildren    int
	StoredCounts
	StoredLink
	ConfigDigest string
	Totals       StoredCounts
}

// StoredCounts is what a controller counted over a span of time: how
// often it connected to the broker again, how often its door was opened,
// and how its links fared.
type StoredCounts struct {
	Reconnects int
	Opens      int
	StoredLinkCounts
}

// StoredLinkCounts is how a controller's links fared over a span of time:
// the code checks it sent and those whose reply never came, the TCP
// segments it sent for the first time, sent again, and dropped, and the
// times its Wi-Fi station lost its access point and moved to another by
// its own choice.
type StoredLinkCounts struct {
	ChecksSent     int
	ChecksLost     int
	TCPSent        int64
	TCPRetransmits int64
	TCPDrops       int64
	WifiDrops      int
	Roams          int
}

// StoredLink is the Wi-Fi link a controller reported: the system's reason
// code for its latest loss of the access point since it started (0 when
// there was none), and the BSSID and channel of the access point it had
// joined, empty and 0 with no link.
type StoredLink struct {
	WifiDropReason int
	BSSID          string
	Channel        int
}

// StoredSample is a report of the controller of the door whose id is
// DoorID, as the telemetry history keeps it.
type StoredSample struct {
	DoorID int64
	StoredTelemetry
}

// StoredSpread is what a set of values ranged over: their mean, their
// smallest, and their largest.
type StoredSpread struct {
	Mean float64
	Min  int64
	Max  int64
}

// StoredRollup sums up the Samples reports the controller of the door
// whose id is DoorID made in the hour that starts at Hour: the spread of
// their signal strength and free memory, how many of them carried a
// latency (LatencySamples) and the spread of those latencies, nil when
// none did, how often the door
// was opened in all, how its links fared in all, and the mesh layer and
// children and the Wi-Fi link of its last report.
type StoredRollup struct {
	DoorID         int64
	Hour           time.Time
	Samples        int
	Signal         StoredSpread
	LatencySamples int
	Latency        *StoredSpread
	FreeBytes      StoredSpread
	Opens          int
	MeshLayer      int
	MeshChildren   int
	StoredLinkCounts
	StoredLink
}

// TelemetryStore holds the doors' telemetry history: each report as a
// sample, and the hourly rollups of the samples, which are kept longer.
type TelemetryStore interface {
	// AddSample stores s.
	AddSample(ctx context.Context, s StoredSample) error
	// Samples returns the samples of the door whose id is doorID taken
	// at or after from and before to, oldest first.
	Samples(ctx context.Context, doorID int64, from, to time.Time) ([]StoredSample, error)
	// AllSamples returns the samples of every door taken at or after from
	// and before to, ordered by door id and then by time.
	AllSamples(ctx context.Context, from, to time.Time) ([]StoredSample, error)
	// FirstSampleSince returns when the earliest sample taken at or after
	// since was taken, and whether there is one.
	FirstSampleSince(ctx context.Context, since time.Time) (time.Time, bool, error)
	// DeleteSamplesBefore removes every sample taken before before, and
	// returns how many it removed.
	DeleteSamplesBefore(ctx context.Context, before time.Time) (int, error)
	// PutRollups stores rollups, each replacing the one of the same door
	// and hour.
	PutRollups(ctx context.Context, rollups []StoredRollup) error
	// NewestRollup returns the latest hour any rollup sums up, and whether
	// there is one.
	NewestRollup(ctx context.Context) (time.Time, bool, error)
	// Rollups returns the rollups of the door whose id is doorID whose
	// hour starts at or after from and before to, oldest first.
	Rollups(ctx context.Context, doorID int64, from, to time.Time) ([]StoredRollup, error)
	// DeleteRollupsBefore removes every rollup whose hour starts before
	// before, and returns how many it removed.
	DeleteRollupsBefore(ctx context.Context, before time.Time) (int, error)
	// Trends sums up the rollups q selects, ordered by door id and then by
	// start.
	Trends(ctx context.Context, q TrendQuery) ([]StoredTrend, error)
}

// The units a TrendQuery sums rollups up by.
const (
	ByHour = "hour"
	ByDay  = "day"
)

// TrendQuery selects the rollups whose hour starts at or after From and
// before To, summed up by door and by the hour or day (Unit, ByHour or
// ByDay) of Zone they start in.
type TrendQuery struct {
	From time.Time
	To   time.Time
	Zone *time.Location
	Unit string
}

// StoredTrend sums up the rollups of the door whose id is DoorID whose
// hour starts in the hour or day that starts at Start: how many there are
// (the hours its controller reported in), how many reports they sum up,
// the mean of their signal strength means weighted by their reports, how
// many of the reports carried a latency (LatencySamples) and the mean of
// their latency means weighted by those, nil when none did, and how often
// the door was opened in all.
type StoredTrend struct {
	DoorID         int64
	Start          time.Time
	Hours          int
	Samples        int
	Signal         float64
	LatencySamples int
	Latency        *float64
	Opens          int
}

// StoredDoor is a door as the store holds it. ZoneIDs are the zones it is
// in, ascending. A nil PrimaryPictureID is a door without a primary
// picture, which the store sets only through SetPrimaryPicture and clears
// when that picture is deleted; it ignores the field when it stores a door.
// A nil DeletedAt is a door that is not deleted. A nil Controller is a door
// no controller is enrolled as; the store sets it only through
// AttachController, SetController, and DetachController and ignores it
// when it stores a door. Config is the door's configuration overrides,
// each value keyed by the name of the field it overrides, never nil; the
// store sets it only through SetDoorConfig and ignores it when it stores
// a door. A nil FirmwareID is a door that runs
// the site's default firmware; otherwise it names the firmware the door
// runs instead, which the store sets only through SetDoorFirmware and
// ignores when it stores a door. A nil SentConfig is a door the server
// has not sent a configuration since it began keeping track; the store
// sets it only through SetSentConfig and ignores it when it stores a
// door.
type StoredDoor struct {
	ID               int64
	Name             string
	Location         string
	Notes            string
	Public           bool
	ZoneIDs          []int64
	PrimaryPictureID *int64
	DeletedAt        *time.Time
	CreatedAt        time.Time
	Controller       *StoredController
	Config           map[string]string
	FirmwareID       *int64
	SentConfig       *StoredSentConfig
}

// StoredControllerPeriod is one period in which the controller with
// hardware id HardwareID was the controller of the door whose id is
// DoorID: StartedAt is when it became the door's controller, and EndedAt
// when it stopped being it, nil while it still is.
type StoredControllerPeriod struct {
	DoorID     int64
	HardwareID string
	StartedAt  time.Time
	EndedAt    *time.Time
}

// StoredSentConfig is the configuration the server last sent a door: its
// digest, over the payload exactly as published, and when it was first
// sent.
type StoredSentConfig struct {
	Digest string
	At     time.Time
}

// DoorsStore holds the doors aggregate. Doors are never removed; a deleted
// door carries DeletedAt. Door names are unique ignoring case.
type DoorsStore interface {
	// Doors returns every door, deleted ones included, ordered by name
	// compared byte by byte after lowercasing and then by id.
	Doors(ctx context.Context) ([]StoredDoor, error)
	// CurrentDoors returns the doors that are not deleted, ordered as
	// Doors orders them.
	CurrentDoors(ctx context.Context) ([]StoredDoor, error)
	// Door returns the door whose id is id, and whether there is one.
	Door(ctx context.Context, id int64) (StoredDoor, bool, error)
	// HardwareDoor returns the id of the door whose controller has
	// hardware id hardwareID, and whether there is one.
	HardwareDoor(ctx context.Context, hardwareID string) (int64, bool, error)
	// DoorNamed returns the door, deleted or not, whose name is name when
	// both are lowercased, and whether there is one. Names are unique so
	// compared, so there is at most one.
	DoorNamed(ctx context.Context, name string) (StoredDoor, bool, error)
	// CreateDoor stores d, ignoring d.ID, and returns the id it was given.
	CreateDoor(ctx context.Context, d StoredDoor) (int64, error)
	// UpdateDoor stores d's name, location, notes, public flag, and zones
	// over the door whose id is d.ID, and reports whether there is one.
	UpdateDoor(ctx context.Context, d StoredDoor) (bool, error)
	// SetDoorDeleted stores at as the deletion time of the door whose id is
	// id, nil restoring it, and reports whether there is one.
	SetDoorDeleted(ctx context.Context, id int64, at *time.Time) (bool, error)
	// PurgeDoor removes the door whose id is id for good, deleted or not,
	// with every row that refers to it: its pictures, zone memberships,
	// overrides, controller, controller periods, credentials, events,
	// telemetry samples and rollups, and latest firmware update. It reports
	// whether there was one.
	PurgeDoor(ctx context.Context, id int64) (bool, error)
	// AttachController stores c as the controller of the door whose id is
	// id, replacing any it has, and reports whether there is such a door.
	// It also keeps the door's controller periods: at at it ends every
	// period of the door and every period of c.HardwareID that has not
	// ended, and starts one of c.HardwareID on the door at at, so a door
	// and a hardware id each have at most one period that has not ended.
	// Hardware ids are unique: it refuses one another door's controller
	// has.
	AttachController(ctx context.Context, id int64, c StoredController, at time.Time) (bool, error)
	// SetController stores c's connection and state over the controller of
	// the door whose id is id, leaving its hardware id as it is, and
	// reports whether the door has a controller. It leaves the controller
	// periods as they are.
	SetController(ctx context.Context, id int64, c StoredController) (bool, error)
	// DetachController takes the controller off the door whose id is id,
	// ends at at the door's period that has not ended, and reports whether
	// there is such a door.
	DetachController(ctx context.Context, id int64, at time.Time) (bool, error)
	// HardwarePeriods returns every controller period of the hardware id
	// hardwareID, compared exactly, on any door, deleted ones included,
	// the latest to start first, and among equal starts the one stored
	// later first.
	HardwarePeriods(ctx context.Context, hardwareID string) ([]StoredControllerPeriod, error)
	// DoorPeriods returns every controller period of the door whose id is
	// id, the latest to start first, and among equal starts the one
	// stored later first; none when there is no such door.
	DoorPeriods(ctx context.Context, id int64) ([]StoredControllerPeriod, error)
	// SetDoorState stores st as what the controller of the door whose id
	// is id last told of itself and its door, leaving its hardware id and
	// whether it is connected as they are, and reports whether the door
	// has a controller.
	SetDoorState(ctx context.Context, id int64, st StoredDoorState) (bool, error)
	// SetDoorFirmware makes the firmware whose id is firmwareID the one
	// the door whose id is id runs instead of the default, nil making it
	// follow the default, and reports whether there is such a door. It
	// refuses firmware the store does not hold.
	SetDoorFirmware(ctx context.Context, id int64, firmwareID *int64) (bool, error)
	// SetDoorConfig stores config as the configuration overrides of the
	// door whose id is id, replacing those it had, and reports whether
	// there is such a door.
	SetDoorConfig(ctx context.Context, id int64, config map[string]string) (bool, error)
	// SetSentConfig stores sent as the configuration the server last
	// sent the door whose id is id, and reports whether there is such a
	// door.
	SetSentConfig(ctx context.Context, id int64, sent StoredSentConfig) (bool, error)
	// FirmwareVersions returns how many doors that are not deleted have a
	// controller that last reported each firmware version, most doors
	// first and then by version.
	FirmwareVersions(ctx context.Context) ([]StoredVersionCount, error)
}

// StoredVersionCount is how many doors' controllers last reported
// firmware Version.
type StoredVersionCount struct {
	Version string
	Doors   int
}

// StoredCredential is one set of broker credentials issued to the
// controller of the door whose id is DoorID. The store keeps the username
// only; the broker holds the password. UsedAt is when the controller first
// connected with it, nil until it has; RevokedAt is when the broker stopped
// accepting it, nil while it is live.
type StoredCredential struct {
	ID        int64
	DoorID    int64
	Username  string
	IssuedAt  time.Time
	UsedAt    *time.Time
	RevokedAt *time.Time
}

// CredentialsStore holds the broker credentials issued to door
// controllers. Usernames are unique; credentials are never removed.
type CredentialsStore interface {
	// CreateCredential stores c, ignoring c.ID, and returns the id it was
	// given.
	CreateCredential(ctx context.Context, c StoredCredential) (int64, error)
	// DoorCredentials returns the credentials of the door whose id is
	// doorID, oldest first.
	DoorCredentials(ctx context.Context, doorID int64) ([]StoredCredential, error)
	// LiveCredentials returns every credential that is not revoked, ordered
	// by door id and then by id.
	LiveCredentials(ctx context.Context) ([]StoredCredential, error)
	// UseCredential stores at as when the credential whose id is id was
	// first used, and reports whether there is one.
	UseCredential(ctx context.Context, id int64, at time.Time) (bool, error)
	// RevokeCredential stores at as when the credential whose id is id was
	// revoked, and reports whether there is one.
	RevokeCredential(ctx context.Context, id int64, at time.Time) (bool, error)
}

// StoredPicture is a picture of a door as the store holds it, without its
// image data.
type StoredPicture struct {
	ID        int64
	DoorID    int64
	Width     int
	Height    int
	CreatedAt time.Time
}

// PicturesStore holds the pictures of doors: each an image and a thumbnail
// of it.
type PicturesStore interface {
	// AddPicture stores p, ignoring p.ID, with its image and thumbnail, and
	// returns the id it was given.
	AddPicture(ctx context.Context, p StoredPicture, image, thumbnail []byte) (int64, error)
	// Pictures returns the pictures of the door whose id is doorID, oldest
	// first.
	Pictures(ctx context.Context, doorID int64) ([]StoredPicture, error)
	// PictureImage returns the image of the picture whose id is id, of the
	// door whose id is doorID, and whether there is one.
	PictureImage(ctx context.Context, doorID, id int64) ([]byte, bool, error)
	// PictureThumbnail returns the thumbnail of the picture whose id is id,
	// of the door whose id is doorID, and whether there is one.
	PictureThumbnail(ctx context.Context, doorID, id int64) ([]byte, bool, error)
	// SetPrimaryPicture makes the picture whose id is id, which must be one
	// of its own, the primary picture of the door whose id is doorID, and
	// reports whether there is such a door.
	SetPrimaryPicture(ctx context.Context, doorID, id int64) (bool, error)
	// DeletePicture removes the picture whose id is id, of the door whose id
	// is doorID, and reports whether there was one.
	DeletePicture(ctx context.Context, doorID, id int64) (bool, error)
}

// StoredZone is a zone as the store holds it. DoorIDs are the doors in it
// and OpenScheduleIDs the schedules during which its doors are in open
// mode, each ascending.
type StoredZone struct {
	ID              int64
	Name            string
	Description     string
	DoorIDs         []int64
	OpenScheduleIDs []int64
}

// ZonesStore holds the zones aggregate. Zone names are unique ignoring
// case.
type ZonesStore interface {
	// Zones returns every zone, ordered by name compared byte by byte after
	// lowercasing and then by id.
	Zones(ctx context.Context) ([]StoredZone, error)
	// Zone returns the zone whose id is id, and whether there is one.
	Zone(ctx context.Context, id int64) (StoredZone, bool, error)
	// CreateZone stores z, ignoring z.ID, and returns the id it was given.
	CreateZone(ctx context.Context, z StoredZone) (int64, error)
	// UpdateZone stores z over the zone whose id is z.ID, replacing its
	// doors and open-mode schedules, and reports whether there is one.
	UpdateZone(ctx context.Context, z StoredZone) (bool, error)
	// DeleteZone removes the zone whose id is id, taking it off the access
	// rules that name it, and reports whether there was one.
	DeleteZone(ctx context.Context, id int64) (bool, error)
}

// StoredRule is an access rule as the store holds it: members of the group
// whose id is GroupID may enter, with their code, the doors in the zones
// ZoneIDs names while the schedule whose id is ScheduleID is active.
// ZoneIDs are ascending.
type StoredRule struct {
	ID         int64
	GroupID    int64
	ScheduleID int64
	ZoneIDs    []int64
}

// RulesStore holds the access rules aggregate. A rule goes when its group
// is deleted, and a deleted zone leaves the rules that named it; a schedule
// a rule uses cannot be deleted.
type RulesStore interface {
	// Rules returns every rule, ordered by id.
	Rules(ctx context.Context) ([]StoredRule, error)
	// Rule returns the rule whose id is id, and whether there is one.
	Rule(ctx context.Context, id int64) (StoredRule, bool, error)
	// CreateRule stores r, ignoring r.ID, and returns the id it was given.
	CreateRule(ctx context.Context, r StoredRule) (int64, error)
	// UpdateRule stores r over the rule whose id is r.ID, replacing its
	// zones, and reports whether there is one.
	UpdateRule(ctx context.Context, r StoredRule) (bool, error)
	// DeleteRule removes the rule whose id is id, and reports whether there
	// was one.
	DeleteRule(ctx context.Context, id int64) (bool, error)
}

// StoredOverride is an override as the store holds it: from Start up to End
// the door whose id is DoorID is held open or locked, as Kind ("open" or
// "locked") says, whatever its open-mode schedules say. CreatedBy is the id of the user who created it;
// CreatorName is that user's display name, which the store fills when it
// returns an override and ignores when it stores one.
type StoredOverride struct {
	ID          int64
	DoorID      int64
	Kind        string
	Start       time.Time
	End         time.Time
	Reason      string
	CreatedBy   int64
	CreatorName string
	CreatedAt   time.Time
}

// OverridesStore holds the overrides aggregate.
type OverridesStore interface {
	// DoorOverrides returns the overrides of the door whose id is doorID
	// that end after endsAfter, ordered by start and then by id.
	DoorOverrides(ctx context.Context, doorID int64, endsAfter time.Time) ([]StoredOverride, error)
	// UserOverrides returns the overrides the user whose id is userID
	// created, at every door, ordered by id.
	UserOverrides(ctx context.Context, userID int64) ([]StoredOverride, error)
	// Override returns the override whose id is id, and whether there is
	// one.
	Override(ctx context.Context, id int64) (StoredOverride, bool, error)
	// CreateOverride stores o, ignoring o.ID, and returns the id it was
	// given.
	CreateOverride(ctx context.Context, o StoredOverride) (int64, error)
	// UpdateOverride stores o's kind, start, end, and reason over the
	// override whose id is o.ID, and reports whether there is one.
	UpdateOverride(ctx context.Context, o StoredOverride) (bool, error)
	// DeleteOverride removes the override whose id is id, and reports
	// whether there was one.
	DeleteOverride(ctx context.Context, id int64) (bool, error)
}

// StoredEvent is one thing a door did or was told to do, as the store
// holds it: at At, at the door whose id is DoorID, an event of Type, whose
// Outcome is "allowed" or "denied" for Reason. UserID is the user it
// concerns, nil when there is none or the code was unknown; RuleID the
// access rule that decided, nil when none did. RequestID is the id the
// door gave the code check, empty for other events, and Detail says more
// in words. OpenMS is how many milliseconds the door was open, nil but for
// a door closing. StartReason is why a door's controller said it started,
// as it said it, empty for every other event and for a start it gave no
// reason for. DoorName and UserName are the door's name and the user's
// display name, which the store fills when it returns an event (UserName
// empty without a user) and ignores when it stores one.
type StoredEvent struct {
	ID          int64
	At          time.Time
	DoorID      int64
	DoorName    string
	Type        string
	Outcome     string
	Reason      string
	UserID      *int64
	UserName    string
	RuleID      *int64
	RequestID   string
	Detail      string
	OpenMS      *int64
	StartReason string
}

// EventQuery selects a page of events. A zero DoorID or UserID, and an
// empty Type, Outcome, Reason, or StartReason, keeps every event;
// otherwise an event is kept when it has that value. A nil From or To
// leaves the range open on that side; otherwise an event is kept when it
// is at or after From and before To. The page skips Offset events and
// holds at most Limit.
type EventQuery struct {
	DoorID      int64
	UserID      int64
	Type        string
	Outcome     string
	Reason      string
	StartReason string
	From        *time.Time
	To          *time.Time
	Offset      int
	Limit       int
}

// StoredRequest is an access request as the store holds it: what the user
// whose id is UserID asked an administrator, under Title and in Body, and
// when they asked and last changed it. Reply is the administrator's answer,
// empty until there is one, and ResolvedAt when the request was resolved,
// nil while it is open. UserName is the user's display name, which the
// store fills when it returns a request and ignores when it stores one.
type StoredRequest struct {
	ID         int64
	UserID     int64
	UserName   string
	Title      string
	Body       string
	Reply      string
	ResolvedAt *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// RequestQuery selects a page of access requests. An empty Search keeps
// every request; otherwise a request is kept when its title or body, or
// its user's display name or email, contains Search ignoring case. A nil
// Resolved keeps both; otherwise a request is kept when whether it is
// resolved is *Resolved. A zero UserID keeps every user's. The page skips
// Offset requests and holds at most Limit.
type RequestQuery struct {
	Search   string
	Resolved *bool
	UserID   int64
	Offset   int
	Limit    int
}

// RequestsStore holds the access requests aggregate.
type RequestsStore interface {
	// Requests returns the page of requests q selects, newest first and
	// then by id descending, and how many requests q selects on every
	// page together.
	Requests(ctx context.Context, q RequestQuery) ([]StoredRequest, int, error)
	// CreateRequest stores r, ignoring r.ID, and returns the id it was
	// given.
	CreateRequest(ctx context.Context, r StoredRequest) (int64, error)
	// Request returns the request whose id is id, and whether there is
	// one.
	Request(ctx context.Context, id int64) (StoredRequest, bool, error)
	// UserRequests returns the requests of the user whose id is userID,
	// newest first and then by id descending.
	UserRequests(ctx context.Context, userID int64) ([]StoredRequest, error)
	// UpdateRequest stores r's title, body, and update time over the
	// request whose id is r.ID, and reports whether there is one.
	UpdateRequest(ctx context.Context, r StoredRequest) (bool, error)
	// SetRequestReply stores reply as the answer to the request whose id
	// is id, and reports whether there is one.
	SetRequestReply(ctx context.Context, id int64, reply string) (bool, error)
	// SetRequestResolved stores at as when the request whose id is id was
	// resolved, nil for an open one, and reports whether there is one.
	SetRequestResolved(ctx context.Context, id int64, at *time.Time) (bool, error)
	// DeleteRequest removes the request whose id is id, and reports
	// whether there was one.
	DeleteRequest(ctx context.Context, id int64) (bool, error)
}

// EventsStore holds the events aggregate, the activity log. Events are
// only ever added; they outlive the deletion of their door and user.
type EventsStore interface {
	// AddEvent stores e, ignoring e.ID, and returns the id it was given.
	AddEvent(ctx context.Context, e StoredEvent) (int64, error)
	// Events returns the page of events q selects, newest first and then
	// by id descending, and how many events q selects on every page
	// together.
	Events(ctx context.Context, q EventQuery) ([]StoredEvent, int, error)
	// EventStats sums up the events q selects.
	EventStats(ctx context.Context, q EventRange) (StoredEventStats, error)
	// CodeAttempts sums up, door by door, the runs of attempts the events
	// q selects make, doors in id order; a door without events in the
	// range is left out.
	CodeAttempts(ctx context.Context, q AttemptRange) ([]StoredDoorAttempts, error)
}

// AttemptRange selects the events of type Type at or after From and
// before To, at every door when DoorID is zero and otherwise only at the
// door whose id is DoorID. Each door's events, ordered by time and then
// by id, fall into runs: a run starts at the door's first event and at
// every event more than Gap after the door's previous one. An event is
// recognised when its outcome is Allowed or it names a user, and
// unrecognised when its outcome is Denied and it names none. A run holding
// a recognised event is an entry, which took 1 plus the number of
// unrecognised events before its first recognised one in attempts.
type AttemptRange struct {
	DoorID  int64
	Type    string
	From    time.Time
	To      time.Time
	Gap     time.Duration
	Allowed string
	Denied  string
}

// StoredDoorAttempts is how the runs at the door whose id is DoorID went:
// how many were entries, the attempts those took together, how many of
// them took one attempt, and how many runs were not entries.
type StoredDoorAttempts struct {
	DoorID   int64
	Entries  int
	Attempts int
	FirstTry int
	GaveUp   int
}

// EventRange selects the events of type Type at or after From and before
// To, whose days, weekdays, and hours of day are read in Zone.
type EventRange struct {
	Type string
	From time.Time
	To   time.Time
	Zone *time.Location
}

// StoredEventStats sums up a range of events: how many fell on each day
// with each outcome, in each hour of each weekday, had each outcome and
// reason, and happened at each door with each outcome, and how many users
// they named. A day, weekday, or hour without events, and a door without
// any, is left out.
type StoredEventStats struct {
	// Days are ordered by day and then by outcome.
	Days []StoredDayCount
	// Hours are ordered by weekday, Sunday first, and then by hour.
	Hours []StoredHourCount
	// Reasons are ordered by outcome and then by reason.
	Reasons []StoredReasonCount
	// Doors are ordered by door id and then by outcome.
	Doors []StoredDoorCount
	// Users is how many users the events name, each counted once.
	Users int
}

// StoredDayCount is how many events with Outcome fell on Day, the date as
// midnight UTC on it.
type StoredDayCount struct {
	Day     time.Time
	Outcome string
	Count   int
}

// StoredHourCount is how many events fell in the hour of day that starts
// at Hour (0 to 23) on a Weekday.
type StoredHourCount struct {
	Weekday time.Weekday
	Hour    int
	Count   int
}

// StoredReasonCount is how many events had Outcome for Reason.
type StoredReasonCount struct {
	Outcome string
	Reason  string
	Count   int
}

// StoredDoorCount is how many events with Outcome happened at the door
// whose id is DoorID.
type StoredDoorCount struct {
	DoorID  int64
	Outcome string
	Count   int
}

// StoredFirmware is an uploaded firmware image as the store holds it,
// without the image itself: its version, unique, what the uploader said
// of it, the SHA-256 of the image in hex and its size in bytes, and who
// uploaded it when. UploaderName is the uploader's display name, which the
// store fills when it returns firmware and ignores when it stores it.
// Default marks the site's default firmware, which the store sets only
// through SetDefaultFirmware and ClearDefaultFirmware and ignores when it
// stores firmware.
type StoredFirmware struct {
	ID           int64
	Version      string
	Notes        string
	SHA256       string
	Size         int
	UploadedBy   int64
	UploaderName string
	UploadedAt   time.Time
	Default      bool
}

// StoredUpdate is the latest firmware update the server sent the
// controller of the door whose id is DoorID: the version it was told to
// install, the id of the command that told it, a hash of the token that
// lets it download the image, when it was sent, and when the update stops
// counting as under way and the token stops working. FetchedAt is when
// the controller first downloaded the image with the token, nil until it
// does. State is "updating" until it "succeeded" or "failed", at
// FinishedAt, nil until then; Detail says why it failed.
type StoredUpdate struct {
	DoorID     int64
	Version    string
	CommandID  string
	TokenHash  []byte
	SentAt     time.Time
	ExpiresAt  time.Time
	FetchedAt  *time.Time
	State      string
	FinishedAt *time.Time
	Detail     string
}

// FirmwareStore holds the firmware images and the updates the server sent
// the doors, one per door, the latest.
type FirmwareStore interface {
	// AddFirmware stores f, ignoring f.ID and f.Default, with its image,
	// and returns the id it was given. It refuses a version it holds
	// already.
	AddFirmware(ctx context.Context, f StoredFirmware, image []byte) (int64, error)
	// Firmwares returns every firmware, without images, newest upload
	// first and then by id descending.
	Firmwares(ctx context.Context) ([]StoredFirmware, error)
	// Firmware returns the firmware whose id is id, and whether there is
	// one.
	Firmware(ctx context.Context, id int64) (StoredFirmware, bool, error)
	// FirmwareImage returns the image of the firmware whose id is id, and
	// whether there is one.
	FirmwareImage(ctx context.Context, id int64) ([]byte, bool, error)
	// SetDefaultFirmware makes the firmware whose id is id the site's
	// default, and no other, and reports whether there is such firmware.
	SetDefaultFirmware(ctx context.Context, id int64) (bool, error)
	// ClearDefaultFirmware leaves the site without default firmware.
	ClearDefaultFirmware(ctx context.Context) error
	// DeleteFirmware removes the firmware whose id is id, and reports
	// whether there was one. It refuses firmware a door runs instead of
	// the default.
	DeleteFirmware(ctx context.Context, id int64) (bool, error)
	// DoorUpdates returns the latest update of every door that was sent
	// one, ordered by door id.
	DoorUpdates(ctx context.Context) ([]StoredUpdate, error)
	// PutDoorUpdate stores u as the latest update of its door, replacing
	// the one it had. It refuses a door the store does not hold.
	PutDoorUpdate(ctx context.Context, u StoredUpdate) error
}

// StoredCondition is the state of one alert condition: the Kind of alert
// and the Subject it is about, such as one door, whether it is Active,
// Mailed (while active, whether its raise was mailed; once resolved,
// whether the hold-down applies to its next raise), whether its raise
// mail is Owed, waiting until it can be sent, whether its raise is Muted,
// never to be mailed, when it was last raised or resolved, ChangedAt, and
// the Name and Detail its raise mail gives.
type StoredCondition struct {
	Kind      string
	Subject   string
	Active    bool
	Mailed    bool
	Owed      bool
	Muted     bool
	ChangedAt time.Time
	Name      string
	Detail    string
}

// StoredMail is one message of the mail outbox: the Kind of alert it is
// about, its Subject and Text, the bare addresses it goes To, its Status,
// how many Attempts were made to send it, when it was queued
// (CreatedAt), when it is next tried (NextAttemptAt), when it was last
// tried and sent, nil before, and the error of its latest failed attempt,
// LastError.
type StoredMail struct {
	ID            int64
	Kind          string
	Subject       string
	Text          string
	To            []string
	Status        string
	Attempts      int
	CreatedAt     time.Time
	NextAttemptAt time.Time
	LastAttemptAt *time.Time
	SentAt        *time.Time
	LastError     string
}

// AlertsStore holds the alerts aggregate: which kinds of alert are
// enabled, the state of each alert condition, and the mail outbox.
type AlertsStore interface {
	// AlertKinds returns the state stored for each kind of alert, by
	// kind.
	AlertKinds(ctx context.Context) (map[string]string, error)
	// SetAlertKind stores state as the state of the kind of alert named
	// kind.
	SetAlertKind(ctx context.Context, kind, state string) error
	// AlertCondition returns the condition of kind about subject, and
	// whether there is one.
	AlertCondition(ctx context.Context, kind, subject string) (StoredCondition, bool, error)
	// PutAlertCondition stores c over the condition of its kind and
	// subject, or as a new one.
	PutAlertCondition(ctx context.Context, c StoredCondition) error
	// ActiveAlertConditions returns every condition that is active, by
	// kind and then subject, in byte order.
	ActiveAlertConditions(ctx context.Context) ([]StoredCondition, error)
	// OwedAlertConditions returns every condition whose raise mail is
	// owed, by kind and then subject, in byte order.
	OwedAlertConditions(ctx context.Context) ([]StoredCondition, error)
	// AddMail stores m in the outbox, ignoring m.ID, and returns the id it
	// was given.
	AddMail(ctx context.Context, m StoredMail) (int64, error)
	// MailWithStatus returns the messages of the outbox whose status is
	// status, oldest first by id.
	MailWithStatus(ctx context.Context, status string) ([]StoredMail, error)
	// UpdateMail stores m's status, attempts, next attempt, last attempt,
	// sending time, and last error over the message whose id is m.ID, and
	// reports whether there is one.
	UpdateMail(ctx context.Context, m StoredMail) (bool, error)
	// RecentMail returns at most limit messages of the outbox, newest
	// first by id.
	RecentMail(ctx context.Context, limit int) ([]StoredMail, error)
}

// StoredCertificate is what a certificate check keeps of one certificate:
// its Subject and Issuer, each a distinguished name as written by
// pkix.Name.String, and when it expires, NotAfter.
type StoredCertificate struct {
	Subject  string
	Issuer   string
	NotAfter time.Time
}

// StoredCertificateCheck is the latest certificate check of one TLS
// endpoint: its Address (host:port), when it was checked (CheckedAt), what
// the connection reported when it served no certificates (Error, empty
// when it did), whether what it served verified, and why not (Problem).
// Chain is the verified path, or the path found before a later check
// failed, leaf first, or else every certificate served, in order; Anchor
// is the trusted certificate the path ends at, nil when none was reached.
// RunwayDays is the whole days left until the earliest expiry of the
// anchor and of the path's certificates above the leaf's issuer, and
// LeafDays the whole days
// left until the leaf expires, each nil when it could not be worked out.
// Failures is how many checks in a row, this one included, reached no
// server, and Baseline the shape of the chain the endpoint last served
// verified, nil before it first did.
type StoredCertificateCheck struct {
	Address    string
	CheckedAt  time.Time
	Error      string
	Verified   bool
	Problem    string
	Chain      []StoredCertificate
	Anchor     *StoredCertificate
	RunwayDays *int
	LeafDays   *int
	Failures   int
	Baseline   *StoredChainShape
}

// StoredChainLink is one certificate of a chain's shape: its Subject and
// its Issuer, each a distinguished name as written by pkix.Name.String.
type StoredChainLink struct {
	Subject string
	Issuer  string
}

// StoredChainShape is the shape of a verified chain: Links, each
// certificate of the path, leaf first, then the trust anchor; and Since,
// when the check that first found it ran.
type StoredChainShape struct {
	Links []StoredChainLink
	Since time.Time
}

// CertificatesStore holds the latest certificate check of each endpoint.
type CertificatesStore interface {
	// CertificateChecks returns the latest check of every endpoint, by
	// address in byte order.
	CertificateChecks(ctx context.Context) ([]StoredCertificateCheck, error)
	// PutCertificateCheck stores c over the check of its address, or as a
	// new one.
	PutCertificateCheck(ctx context.Context, c StoredCertificateCheck) error
	// DeleteCertificateCheck deletes the check of address, if there is
	// one.
	DeleteCertificateCheck(ctx context.Context, address string) error
}

// Store is the application's persistent state, one interface per aggregate.
type Store interface {
	// Migrate brings the schema up to date. It runs once at startup, before
	// any other method.
	Migrate(ctx context.Context) error
	// Ping asks the database a trivial question, reporting why it could
	// not answer.
	Ping(ctx context.Context) error
	SettingsStore
	UsersStore
	GroupsStore
	SessionsStore
	TokensStore
	SchedulesStore
	DoorsStore
	PicturesStore
	ZonesStore
	RulesStore
	OverridesStore
	CredentialsStore
	EventsStore
	TelemetryStore
	FirmwareStore
	RequestsStore
	AlertsStore
	CertificatesStore
}

// Message is one message the broker carries: its topic, its payload, and
// whether the broker keeps it as the topic's retained message, which a
// later subscriber receives first.
type Message struct {
	Topic    string
	Payload  []byte
	Retained bool
}

// BrokerClient is a client the broker lets connect with Username and
// Password, allowed to publish to the topics Publish matches and to
// subscribe to the topic filters Subscribe matches, and to nothing else.
// Entries are MQTT topic filters, in which %c stands for the client id of
// the connection, so one client can be shared by connections each confined
// to their own topics.
type BrokerClient struct {
	Username  string
	Password  string
	Publish   []string
	Subscribe []string
}

// ErrNoClient is what Broker.DeleteClient reports for a username the
// broker does not have.
var ErrNoClient = errors.New("the broker has no such client")

// Broker is the MQTT broker the door controllers connect to. The
// application connects to it as a client allowed everything, and manages
// the clients the controllers connect as.
type Broker interface {
	// Publish sends m, at least once.
	Publish(ctx context.Context, m Message) error
	// Subscribe subscribes the application to the topic filters and
	// returns the channel the broker delivers the messages they match on,
	// each retained message first. The channel is closed when the
	// connection to the broker ends.
	Subscribe(ctx context.Context, filters []string) (<-chan Message, error)
	// CreateClient adds c to the clients the broker accepts. It refuses a
	// username the broker has already.
	CreateClient(ctx context.Context, c BrokerClient) error
	// DeleteClient removes the client named username, disconnecting it.
	// It refuses a username the broker does not have with ErrNoClient.
	DeleteClient(ctx context.Context, username string) error
	// Connected reports whether the application's connection to the
	// broker is up.
	Connected() bool
}

// IdentityClient is the site as a client an OpenID Connect provider knows:
// the id and secret it was registered with, the scopes it asks for, and the
// address the provider sends the browser back to.
type IdentityClient struct {
	ID          string
	Secret      string
	Scopes      []string
	RedirectURL string
}

// IdentityGrant is what a provider gave for a sign-in: the claims of its ID
// token and the access token its userinfo endpoint takes.
type IdentityGrant struct {
	Claims      map[string]any
	AccessToken string
}

// Identity reaches OpenID Connect providers.
type Identity interface {
	// Discover reads the configuration the provider whose issuer is issuer
	// publishes.
	Discover(ctx context.Context, issuer string) (IdentityProvider, error)
}

// IdentityProvider is one OpenID Connect provider, discovered.
type IdentityProvider interface {
	// AuthURL is the address of the provider's sign-in page for c, asking
	// for an authorization code and carrying state, nonce, and the S256
	// challenge of verifier.
	AuthURL(c IdentityClient, state, nonce, verifier string) string
	// Exchange redeems code, with verifier, at the provider's token
	// endpoint, and returns the claims of the ID token it answers with once
	// the token's signature, issuer, audience (c's id), and expiry are
	// verified.
	Exchange(ctx context.Context, c IdentityClient, code, verifier string) (IdentityGrant, error)
	// UserInfo returns the claims the provider's userinfo endpoint answers
	// accessToken with.
	UserInfo(ctx context.Context, accessToken string) (map[string]any, error)
	// EndSessionURL is the provider's end_session_endpoint, empty when its
	// configuration names none.
	EndSessionURL() string
}

// MailSecurity is how a connection to a mail server is protected.
type MailSecurity string

// The ways a connection to a mail server is protected.
const (
	// MailTLS speaks TLS from the first byte (implicit TLS, SMTPS).
	MailTLS MailSecurity = "tls"
	// MailStartTLS connects in the clear and upgrades with STARTTLS before
	// anything else is said, failing when the server refuses it.
	MailStartTLS MailSecurity = "starttls"
	// MailNone stays in the clear.
	MailNone MailSecurity = "none"
)

// MailServer is an SMTP server and how to reach it. TLS verifies the
// server's certificate for Host. Username, when not empty, signs in with
// PLAIN authentication, over a connection in the clear too when Security
// is MailNone.
type MailServer struct {
	Host     string
	Port     int
	Security MailSecurity
	Username string
	Password string
}

// Envelope is who a message is from and whom it is delivered to, as the
// SMTP conversation names them: bare addresses.
type Envelope struct {
	From string
	To   []string
}

// Mailer hands messages to mail servers.
type Mailer interface {
	// Send delivers message, an Internet message with CR LF line ends, to
	// envelope's recipients through server, or returns what the
	// connection or the server reported.
	Send(ctx context.Context, server MailServer, envelope Envelope, message []byte) error
}

// CertificateProbe reaches TLS servers to see the certificates they serve.
type CertificateProbe interface {
	// Served connects to host at port over TLS 1.2 or 1.3, naming host as
	// the server name (SNI), and returns each certificate the server
	// served, as DER, in the order it served them, without verifying any;
	// or what the connection or the handshake reported.
	Served(ctx context.Context, host string, port int) ([][]byte, error)
}

// Factory constructs connectors. It has one method per connector.
type Factory interface {
	Clock() Clock
	Entropy() Entropy
	Environment() Environment
	TimeZones() TimeZones
	Log() Log
	Store() Store
	Broker() Broker
	Identity() Identity
	Resolver() Resolver
	Mailer() Mailer
	CertificateProbe() CertificateProbe
}
