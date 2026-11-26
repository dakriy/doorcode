package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dakriy/doorcode/internal/connector"
)

// doorColumns lists the doors columns, the ids of each door's zones, its
// controller's columns, all null without one, its configuration
// overrides, its firmware, the configuration it was last sent, and the
// start of its controller period that has not ended, which is its
// controller's Since, in the order doorFields reads them, from
// doorTables.
const (
	doorColumns = `doors.id, doors.name, doors.location, doors.notes, doors.public, doors.primary_picture_id, doors.deleted_at,
	doors.created_at,
	array(select zone_id from zone_doors where door_id = doors.id order by zone_id),
	c.hardware_id, c.firmware_version, c.signal, c.online, c.last_seen_at, c.door_state, c.opened_at, c.held_open, c.unresponsive,
	c.telemetry, c.config_mismatch_since, c.config_starts, c.config_starts_since, c.config_reverted_digest, c.config_reverted_at, doors.config, doors.firmware_id,
	doors.sent_config_digest, doors.sent_config_at, p.started_at`
	doorTables = `doors left join door_controllers c on c.door_id = doors.id
	left join door_controller_periods p on p.door_id = doors.id and p.ended_at is null`
)

// scannedDoor is a door as a row holds it, its controller's columns and
// the configuration it was last sent nullable.
type scannedDoor struct {
	connector.StoredDoor
	controller struct {
		hardwareID, firmwareVersion, doorState, revertedDigest       *string
		signal, starts                                               *int
		online, heldOpen, unresponsive                               *bool
		lastSeenAt, openedAt, mismatchSince, startsSince, revertedAt *time.Time
		telemetry                                                    *connector.StoredTelemetry
	}
	sentDigest      *string
	sentAt          *time.Time
	controllerSince *time.Time
}

func doorFields(d *scannedDoor) []any {
	c := &d.controller
	return []any{&d.ID, &d.Name, &d.Location, &d.Notes, &d.Public, &d.PrimaryPictureID, &d.DeletedAt, &d.CreatedAt,
		&d.ZoneIDs, &c.hardwareID, &c.firmwareVersion, &c.signal, &c.online, &c.lastSeenAt,
		&c.doorState, &c.openedAt, &c.heldOpen, &c.unresponsive, &c.telemetry, &c.mismatchSince, &c.starts, &c.startsSince, &c.revertedDigest, &c.revertedAt,
		&d.Config, &d.FirmwareID, &d.sentDigest, &d.sentAt, &d.controllerSince}
}

// door is the door, with its controller and the configuration it was
// last sent when the row has them.
func (d scannedDoor) door() connector.StoredDoor {
	c := d.controller
	if c.hardwareID != nil {
		d.Controller = &connector.StoredController{HardwareID: *c.hardwareID, Since: *d.controllerSince, Online: *c.online, StoredDoorState: connector.StoredDoorState{
			FirmwareVersion: *c.firmwareVersion, Signal: *c.signal, LastSeenAt: *c.lastSeenAt,
			DoorState: *c.doorState, OpenedAt: c.openedAt, HeldOpen: *c.heldOpen, Unresponsive: *c.unresponsive, Telemetry: c.telemetry,
			ConfigMismatchSince: c.mismatchSince, ConfigStarts: *c.starts, ConfigStartsSince: c.startsSince, ConfigRevertedDigest: *c.revertedDigest, ConfigRevertedAt: c.revertedAt,
		}}
	}
	if d.sentDigest != nil {
		d.SentConfig = &connector.StoredSentConfig{Digest: *d.sentDigest, At: *d.sentAt}
	}
	return d.StoredDoor
}

// doorsOrder orders doors by name compared byte by byte after
// lowercasing, then by id.
const doorsOrder = ` order by lower(doors.name) collate "C", doors.id`

// Doors returns every door in name order.
func (s *Store) Doors(ctx context.Context) ([]connector.StoredDoor, error) {
	return s.doorsQuery(ctx, `select `+doorColumns+` from `+doorTables+doorsOrder)
}

// CurrentDoors returns the doors without a deletion time in name order.
func (s *Store) CurrentDoors(ctx context.Context) ([]connector.StoredDoor, error) {
	return s.doorsQuery(ctx, `select `+doorColumns+` from `+doorTables+` where doors.deleted_at is null`+doorsOrder)
}

// doorsQuery returns the doors query selects.
func (s *Store) doorsQuery(ctx context.Context, query string) ([]connector.StoredDoor, error) {
	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	scanned, err := pgx.CollectRows(rows, scanned(doorFields))
	doors := []connector.StoredDoor{}
	for _, d := range scanned {
		doors = append(doors, d.door())
	}
	return doors, err
}

// Door returns the door with id.
func (s *Store) Door(ctx context.Context, id int64) (connector.StoredDoor, bool, error) {
	var d scannedDoor
	err := s.pool.QueryRow(ctx, `select `+doorColumns+` from `+doorTables+` where doors.id = $1`, id).Scan(doorFields(&d)...)
	return found(d.door(), err)
}

// HardwareDoor returns the id of the door whose controller has hardwareID.
func (s *Store) HardwareDoor(ctx context.Context, hardwareID string) (int64, bool, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `select door_id from door_controllers where hardware_id = $1`, hardwareID).Scan(&id)
	return found(id, err)
}

// DoorNamed returns the door whose lowercased name is name lowercased.
func (s *Store) DoorNamed(ctx context.Context, name string) (connector.StoredDoor, bool, error) {
	var d scannedDoor
	err := s.pool.QueryRow(ctx, `select `+doorColumns+` from `+doorTables+` where lower(doors.name) = lower($1)`, name).Scan(doorFields(&d)...)
	return found(d.door(), err)
}

// AttachController stores c as the controller of the door with id, ends
// at c.Since the open periods of the door and of c's hardware id, and
// starts c's; the controllers' unique hardware id refuses one another
// door's controller has.
func (s *Store) AttachController(ctx context.Context, id int64, c connector.StoredController) (bool, error) {
	return s.lockedDoor(ctx, id, func(tx pgx.Tx) error {
		if err := deleteController(ctx, tx, id); err != nil {
			return err
		}
		if err := startPeriod(ctx, tx, id, c); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			insert into door_controllers (door_id, hardware_id, firmware_version, signal, online, last_seen_at,
				door_state, opened_at, held_open, unresponsive, telemetry, config_mismatch_since, config_starts, config_starts_since,
				config_reverted_digest, config_reverted_at)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)`, id, c.HardwareID, c.FirmwareVersion, c.Signal,
			c.Online, c.LastSeenAt, c.DoorState, c.OpenedAt, c.HeldOpen, c.Unresponsive, c.Telemetry, c.ConfigMismatchSince, c.ConfigStarts,
			c.ConfigStartsSince, c.ConfigRevertedDigest, c.ConfigRevertedAt)
		return err
	})
}

// deleteController removes the controller of the door with id, within tx.
func deleteController(ctx context.Context, tx pgx.Tx, id int64) error {
	_, err := tx.Exec(ctx, `delete from door_controllers where door_id = $1`, id)
	return err
}

// startPeriod ends at c.Since the open periods of the door with id and of
// c's hardware id, and starts c's on the door, within tx.
func startPeriod(ctx context.Context, tx pgx.Tx, id int64, c connector.StoredController) error {
	if _, err := tx.Exec(ctx, `
		update door_controller_periods set ended_at = $3
		where ended_at is null and (door_id = $1 or hardware_id = $2)`, id, c.HardwareID, c.Since); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `insert into door_controller_periods (door_id, hardware_id, started_at) values ($1, $2, $3)`,
		id, c.HardwareID, c.Since)
	return err
}

// SetController stores c's connection and state over the controller of
// the door with id, leaving its hardware id as it is.
func (s *Store) SetController(ctx context.Context, id int64, c connector.StoredController) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		update door_controllers set online = $2, firmware_version = $3, signal = $4, last_seen_at = $5, door_state = $6, opened_at = $7,
			held_open = $8, unresponsive = $9, telemetry = $10, config_mismatch_since = $11, config_starts = $12,
			config_starts_since = $13, config_reverted_digest = $14, config_reverted_at = $15
		where door_id = $1`, id, c.Online, c.FirmwareVersion, c.Signal, c.LastSeenAt, c.DoorState, c.OpenedAt, c.HeldOpen, c.Unresponsive,
		c.Telemetry, c.ConfigMismatchSince, c.ConfigStarts, c.ConfigStartsSince, c.ConfigRevertedDigest, c.ConfigRevertedAt)
	return tag.RowsAffected() == 1, err
}

// DetachController removes the controller of the door with id and ends
// its open period at at.
func (s *Store) DetachController(ctx context.Context, id int64, at time.Time) (bool, error) {
	return s.lockedDoor(ctx, id, func(tx pgx.Tx) error {
		if err := deleteController(ctx, tx, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `update door_controller_periods set ended_at = $2 where door_id = $1 and ended_at is null`, id, at)
		return err
	})
}

// lockedDoor runs change in a transaction holding the row of the door
// with id, and reports whether there is one; change runs only when there
// is.
func (s *Store) lockedDoor(ctx context.Context, id int64, change func(tx pgx.Tx) error) (bool, error) {
	var locked bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `select 1 from doors where id = $1 for update`, id)
		locked = tag.RowsAffected() == 1
		if err != nil || !locked {
			return err
		}
		return change(tx)
	})
	return locked, err
}

// HardwarePeriods returns the periods of hardwareID, latest start first,
// then the later stored first.
func (s *Store) HardwarePeriods(ctx context.Context, hardwareID string) ([]connector.StoredControllerPeriod, error) {
	rows, err := s.pool.Query(ctx, `
		select door_id, hardware_id, started_at, ended_at from door_controller_periods
		where hardware_id = $1 order by started_at desc, id desc`, hardwareID)
	return collectedPeriods(rows, err)
}

// DoorPeriods returns the periods of the door with id, latest start
// first, then the later stored first.
func (s *Store) DoorPeriods(ctx context.Context, id int64) ([]connector.StoredControllerPeriod, error) {
	rows, err := s.pool.Query(ctx, `
		select door_id, hardware_id, started_at, ended_at from door_controller_periods
		where door_id = $1 order by started_at desc, id desc`, id)
	return collectedPeriods(rows, err)
}

// collectedPeriods reads the controller periods of rows, which err may
// say could not be queried.
func collectedPeriods(rows pgx.Rows, err error) ([]connector.StoredControllerPeriod, error) {
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanned(func(p *connector.StoredControllerPeriod) []any {
		return []any{&p.DoorID, &p.HardwareID, &p.From, &p.Until}
	}))
}

// SetDoorState stores st over the state columns of the door's controller,
// leaving its hardware id and online status as they are.
func (s *Store) SetDoorState(ctx context.Context, id int64, st connector.StoredDoorState) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		update door_controllers set firmware_version = $2, signal = $3, last_seen_at = $4, door_state = $5, opened_at = $6,
			held_open = $7, unresponsive = $8, telemetry = $9, config_mismatch_since = $10, config_starts = $11,
			config_starts_since = $12, config_reverted_digest = $13, config_reverted_at = $14
		where door_id = $1`, id, st.FirmwareVersion, st.Signal, st.LastSeenAt, st.DoorState, st.OpenedAt, st.HeldOpen, st.Unresponsive, st.Telemetry,
		st.ConfigMismatchSince, st.ConfigStarts, st.ConfigStartsSince, st.ConfigRevertedDigest, st.ConfigRevertedAt)
	return tag.RowsAffected() == 1, err
}

// SetDoorFirmware stores firmwareID as the firmware the door with id runs
// instead of the default; the foreign key refuses firmware there is not.
func (s *Store) SetDoorFirmware(ctx context.Context, id int64, firmwareID *int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `update doors set firmware_id = $2 where id = $1`, id, firmwareID)
	return tag.RowsAffected() == 1, err
}

// SetDoorConfig stores config as the configuration overrides of the door
// with id.
func (s *Store) SetDoorConfig(ctx context.Context, id int64, config map[string]string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `update doors set config = $2 where id = $1`, id, config)
	return tag.RowsAffected() == 1, err
}

// SetSentConfig stores sent as the configuration the door with id was
// last sent.
func (s *Store) SetSentConfig(ctx context.Context, id int64, sent connector.StoredSentConfig) (bool, error) {
	tag, err := s.pool.Exec(ctx, `update doors set sent_config_digest = $2, sent_config_at = $3 where id = $1`, id, sent.Digest, sent.At)
	return tag.RowsAffected() == 1, err
}

// credentialColumns lists the door_credentials columns in the order
// credentialFields reads them.
const credentialColumns = `id, door_id, username, issued_at, used_at, revoked_at`

func credentialFields(c *connector.StoredCredential) []any {
	return []any{&c.ID, &c.DoorID, &c.Username, &c.IssuedAt, &c.UsedAt, &c.RevokedAt}
}

// CreateCredential inserts c and returns its id.
func (s *Store) CreateCredential(ctx context.Context, c connector.StoredCredential) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `
		insert into door_credentials (door_id, username, issued_at, used_at, revoked_at) values ($1, $2, $3, $4, $5) returning id`,
		c.DoorID, c.Username, c.IssuedAt, c.UsedAt, c.RevokedAt).Scan(&id)
	return id, err
}

// DoorCredentials returns the door's credentials in id order.
func (s *Store) DoorCredentials(ctx context.Context, doorID int64) ([]connector.StoredCredential, error) {
	rows, err := s.pool.Query(ctx, `select `+credentialColumns+` from door_credentials where door_id = $1 order by id`, doorID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanned(credentialFields))
}

// LiveCredentials returns the credentials not revoked, by door and id.
func (s *Store) LiveCredentials(ctx context.Context) ([]connector.StoredCredential, error) {
	rows, err := s.pool.Query(ctx, `select `+credentialColumns+` from door_credentials where revoked_at is null order by door_id, id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanned(credentialFields))
}

// UseCredential stores at as when the credential with id was first used.
func (s *Store) UseCredential(ctx context.Context, id int64, at time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `update door_credentials set used_at = $2 where id = $1`, id, at)
	return tag.RowsAffected() == 1, err
}

// RevokeCredential stores at as when the credential with id was revoked.
func (s *Store) RevokeCredential(ctx context.Context, id int64, at time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `update door_credentials set revoked_at = $2 where id = $1`, id, at)
	return tag.RowsAffected() == 1, err
}

// CreateDoor inserts d with its open schedules and zones and returns its
// id.
func (s *Store) CreateDoor(ctx context.Context, d connector.StoredDoor) (int64, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			insert into doors (name, location, notes, public, deleted_at, created_at) values ($1, $2, $3, $4, $5, $6) returning id`,
			d.Name, d.Location, d.Notes, d.Public, d.DeletedAt, d.CreatedAt).Scan(&d.ID)
		if err != nil {
			return err
		}
		return linkDoor(ctx, tx, d)
	})
	return d.ID, err
}

// UpdateDoor stores d over the door with d.ID and replaces its zones.
func (s *Store) UpdateDoor(ctx context.Context, d connector.StoredDoor) (bool, error) {
	var updated bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update doors set name = $2, location = $3, notes = $4, public = $5 where id = $1`,
			d.ID, d.Name, d.Location, d.Notes, d.Public)
		updated = tag.RowsAffected() == 1
		if err != nil || !updated {
			return err
		}
		return linkDoor(ctx, tx, d)
	})
	return updated, err
}

// linkDoor replaces the zones of the door with d.ID within tx.
func linkDoor(ctx context.Context, tx pgx.Tx, d connector.StoredDoor) error {
	_, err := tx.Exec(ctx, `delete from zone_doors where door_id = $1`, d.ID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into zone_doors (door_id, zone_id) select $1, unnest($2::bigint[])`, d.ID, d.ZoneIDs)
	return err
}

// SetDoorDeleted stores at as the deletion time of the door with id.
func (s *Store) SetDoorDeleted(ctx context.Context, id int64, at *time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `update doors set deleted_at = $2 where id = $1`, id, at)
	return tag.RowsAffected() == 1, err
}

// PurgeDoor deletes the door with id and the rows that refer to it; the
// foreign keys cascade to its zone memberships, rules, overrides,
// controller, and credentials. Its pictures go first, so the door's
// primary picture is cleared before the door goes.
func (s *Store) PurgeDoor(ctx context.Context, id int64) (bool, error) {
	return s.purge(ctx, id,
		`delete from events where door_id = $1`,
		`delete from telemetry_samples where door_id = $1`,
		`delete from telemetry_rollups where door_id = $1`,
		`delete from door_updates where door_id = $1`,
		`delete from door_pictures where door_id = $1`,
		`delete from doors where id = $1`)
}

// AddPicture inserts p with its image and thumbnail and returns its id.
func (s *Store) AddPicture(ctx context.Context, p connector.StoredPicture, image, thumbnail []byte) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `
		insert into door_pictures (door_id, width, height, image, thumbnail, created_at) values ($1, $2, $3, $4, $5, $6) returning id`,
		p.DoorID, p.Width, p.Height, image, thumbnail, p.CreatedAt).Scan(&id)
	return id, err
}

// Pictures returns the door's pictures in id order, without their data.
func (s *Store) Pictures(ctx context.Context, doorID int64) ([]connector.StoredPicture, error) {
	rows, err := s.pool.Query(ctx, `
		select id, door_id, width, height, created_at from door_pictures where door_id = $1 order by id`, doorID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (connector.StoredPicture, error) {
		var p connector.StoredPicture
		err := row.Scan(&p.ID, &p.DoorID, &p.Width, &p.Height, &p.CreatedAt)
		return p, err
	})
}

// PictureImage returns the image of the door's picture with id.
func (s *Store) PictureImage(ctx context.Context, doorID, id int64) ([]byte, bool, error) {
	var data []byte
	err := s.pool.QueryRow(ctx, `select image from door_pictures where door_id = $1 and id = $2`, doorID, id).Scan(&data)
	return found(data, err)
}

// PictureThumbnail returns the thumbnail of the door's picture with id.
func (s *Store) PictureThumbnail(ctx context.Context, doorID, id int64) ([]byte, bool, error) {
	var data []byte
	err := s.pool.QueryRow(ctx, `select thumbnail from door_pictures where door_id = $1 and id = $2`, doorID, id).Scan(&data)
	return found(data, err)
}

// SetPrimaryPicture makes the picture with id the door's primary picture;
// the foreign key refuses a picture of another door.
func (s *Store) SetPrimaryPicture(ctx context.Context, doorID, id int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `update doors set primary_picture_id = $2 where id = $1`, doorID, id)
	return tag.RowsAffected() == 1, err
}

// DeletePicture removes the door's picture with id; the foreign key clears
// the door's primary picture when it was this one.
func (s *Store) DeletePicture(ctx context.Context, doorID, id int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `delete from door_pictures where door_id = $1 and id = $2`, doorID, id)
	return tag.RowsAffected() == 1, err
}

// zoneColumns lists the zones columns, and the ids of each zone's doors
// and open-mode schedules, in the order zoneFields reads them.
const zoneColumns = `id, name, description,
	array(select door_id from zone_doors where zone_id = zones.id order by door_id),
	array(select schedule_id from zone_open_schedules where zone_id = zones.id order by schedule_id)`

func zoneFields(z *connector.StoredZone) []any {
	return []any{&z.ID, &z.Name, &z.Description, &z.DoorIDs, &z.OpenScheduleIDs}
}

// Zones returns every zone in name order.
func (s *Store) Zones(ctx context.Context) ([]connector.StoredZone, error) {
	rows, err := s.pool.Query(ctx, `select `+zoneColumns+` from zones order by lower(name) collate "C", id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanned(zoneFields))
}

// Zone returns the zone with id.
func (s *Store) Zone(ctx context.Context, id int64) (connector.StoredZone, bool, error) {
	var z connector.StoredZone
	err := s.pool.QueryRow(ctx, `select `+zoneColumns+` from zones where id = $1`, id).Scan(zoneFields(&z)...)
	return found(z, err)
}

// CreateZone inserts z with its doors and open-mode schedules and returns
// its id.
func (s *Store) CreateZone(ctx context.Context, z connector.StoredZone) (int64, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `insert into zones (name, description) values ($1, $2) returning id`, z.Name, z.Description).Scan(&z.ID)
		if err != nil {
			return err
		}
		return fillZone(ctx, tx, z)
	})
	return z.ID, err
}

// UpdateZone stores z over the zone with z.ID and replaces its doors and
// open-mode schedules.
func (s *Store) UpdateZone(ctx context.Context, z connector.StoredZone) (bool, error) {
	var updated bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update zones set name = $2, description = $3 where id = $1`, z.ID, z.Name, z.Description)
		updated = tag.RowsAffected() == 1
		if err != nil || !updated {
			return err
		}
		return fillZone(ctx, tx, z)
	})
	return updated, err
}

// fillZone replaces the doors and open-mode schedules of the zone with
// z.ID within tx.
func fillZone(ctx context.Context, tx pgx.Tx, z connector.StoredZone) error {
	if _, err := tx.Exec(ctx, `delete from zone_doors where zone_id = $1`, z.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `insert into zone_doors (zone_id, door_id) select $1, unnest($2::bigint[])`, z.ID, z.DoorIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `delete from zone_open_schedules where zone_id = $1`, z.ID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `insert into zone_open_schedules (zone_id, schedule_id) select $1, unnest($2::bigint[])`, z.ID, z.OpenScheduleIDs)
	return err
}

// DeleteZone removes the zone with id; its doors stay.
func (s *Store) DeleteZone(ctx context.Context, id int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `delete from zones where id = $1`, id)
	return tag.RowsAffected() == 1, err
}
