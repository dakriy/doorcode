package memstore

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/dakriy/doorcode/internal/connector"
)

// controllerCopy is a copy of c.
func controllerCopy(c *connector.StoredController) *connector.StoredController {
	if c == nil {
		return nil
	}
	copied := *c
	copied.StoredDoorState = stateCopy(c.StoredDoorState)
	return &copied
}

// stateCopy is a copy of st.
func stateCopy(st connector.StoredDoorState) connector.StoredDoorState {
	st.OpenedAt = clone(st.OpenedAt)
	st.ConfigMismatchSince = clone(st.ConfigMismatchSince)
	st.ConfigStartsSince = clone(st.ConfigStartsSince)
	st.ConfigRevertedAt = clone(st.ConfigRevertedAt)
	if st.Telemetry != nil {
		t := *st.Telemetry
		st.Telemetry = &t
	}
	return st
}

// doorOut is a copy of d with the zones it is in.
func (s *Store) doorOut(d connector.StoredDoor) connector.StoredDoor {
	d.ZoneIDs = s.zonesOf(d.ID)
	d.PrimaryPictureID = clone(d.PrimaryPictureID)
	d.DeletedAt = clone(d.DeletedAt)
	d.Controller = controllerCopy(d.Controller)
	d.Config = maps.Clone(d.Config)
	d.FirmwareID = clone(d.FirmwareID)
	d.SentConfig = clone(d.SentConfig)
	return d
}

// zonesOf is the zones the door whose id is id is in, ascending.
func (s *Store) zonesOf(id int64) []int64 {
	zones := []int64{}
	for link := range s.zoneDoors {
		if link.b == id {
			zones = append(zones, link.a)
		}
	}
	slices.Sort(zones)
	return zones
}

// doorNameTaken reports whether a door other than the one whose id is id
// has name, ignoring case.
func (s *Store) doorNameTaken(name string, id int64) bool {
	return nameTaken(s.doors, func(d connector.StoredDoor) string { return d.Name }, name, id)
}

// checkDoorLinks refuses zones the store does not hold.
func (s *Store) checkDoorLinks(d connector.StoredDoor) error {
	if !allExist(s.zones, d.ZoneIDs) {
		return errNoReference
	}
	return nil
}

// linkZones makes the zones whose ids are zoneIDs the zones of the door
// whose id is doorID.
func (s *Store) linkZones(doorID int64, zoneIDs []int64) {
	maps.DeleteFunc(s.zoneDoors, func(link pair, _ bool) bool { return link.b == doorID })
	for _, zoneID := range zoneIDs {
		s.zoneDoors[pair{zoneID, doorID}] = true
	}
}

// Doors returns every door in name order.
func (s *Store) Doors(_ context.Context) ([]connector.StoredDoor, error) {
	return s.doorsWhere(func(connector.StoredDoor) bool { return true }), nil
}

// CurrentDoors returns the doors that are not deleted in name order.
func (s *Store) CurrentDoors(_ context.Context) ([]connector.StoredDoor, error) {
	return s.doorsWhere(func(d connector.StoredDoor) bool { return d.DeletedAt == nil }), nil
}

// doorsWhere returns the doors keep holds for in name order.
func (s *Store) doorsWhere(keep func(connector.StoredDoor) bool) []connector.StoredDoor {
	s.mu.Lock()
	defer s.mu.Unlock()
	doors := []connector.StoredDoor{}
	for _, d := range s.doors {
		if keep(d) {
			doors = append(doors, s.doorOut(d))
		}
	}
	byName(doors, func(d connector.StoredDoor) string { return d.Name }, func(d connector.StoredDoor) int64 { return d.ID })
	return doors
}

// Door returns the door whose id is id.
func (s *Store) Door(_ context.Context, id int64) (connector.StoredDoor, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.doors[id]
	if !ok {
		return connector.StoredDoor{}, false, nil
	}
	return s.doorOut(d), true, nil
}

// HardwareDoor returns the id of the door whose controller has hardwareID.
func (s *Store) HardwareDoor(_ context.Context, hardwareID string) (int64, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.doors {
		if d.Controller != nil && d.Controller.HardwareID == hardwareID {
			return d.ID, true, nil
		}
	}
	return 0, false, nil
}

// DoorNamed returns the door whose name is name ignoring case.
func (s *Store) DoorNamed(_ context.Context, name string) (connector.StoredDoor, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.doors {
		if strings.EqualFold(d.Name, name) {
			return s.doorOut(d), true, nil
		}
	}
	return connector.StoredDoor{}, false, nil
}

// CreateDoor stores d and returns its id.
func (s *Store) CreateDoor(_ context.Context, d connector.StoredDoor) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.doorNameTaken(d.Name, 0) {
		return 0, errDuplicate
	}
	if err := s.checkDoorLinks(d); err != nil {
		return 0, err
	}
	stored := connector.StoredDoor{
		ID: s.next("doors"), Name: d.Name, Location: d.Location, Notes: d.Notes, Public: d.Public,
		DeletedAt: clone(d.DeletedAt), CreatedAt: d.CreatedAt,
		Config: map[string]string{},
	}
	s.doors[stored.ID] = stored
	s.linkZones(stored.ID, d.ZoneIDs)
	return stored.ID, nil
}

// UpdateDoor stores d's name, location, notes, public flag, and zones.
func (s *Store) UpdateDoor(_ context.Context, d connector.StoredDoor) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.doors[d.ID]
	if !ok {
		return false, nil
	}
	if s.doorNameTaken(d.Name, d.ID) {
		return false, errDuplicate
	}
	if err := s.checkDoorLinks(d); err != nil {
		return false, err
	}
	stored.Name = d.Name
	stored.Location = d.Location
	stored.Notes = d.Notes
	stored.Public = d.Public
	s.doors[d.ID] = stored
	s.linkZones(d.ID, d.ZoneIDs)
	return true, nil
}

// changeDoor applies change to the door whose id is id, when there is one.
func (s *Store) changeDoor(id int64, change func(d *connector.StoredDoor) error) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.doors[id]
	if !ok {
		return false, nil
	}
	if err := change(&d); err != nil {
		return false, err
	}
	s.doors[id] = d
	return true, nil
}

// SetDoorDeleted stores at as the door's deletion time.
func (s *Store) SetDoorDeleted(_ context.Context, id int64, at *time.Time) (bool, error) {
	return s.changeDoor(id, func(d *connector.StoredDoor) error {
		d.DeletedAt = clone(at)
		return nil
	})
}

// hardwareTaken reports whether a door other than the one whose id is id
// has a controller with hardwareID.
func (s *Store) hardwareTaken(hardwareID string, id int64) bool {
	for _, other := range s.doors {
		if other.ID != id && other.Controller != nil && other.Controller.HardwareID == hardwareID {
			return true
		}
	}
	return false
}

// AttachController stores c as the door's controller, ending at at the
// periods of the door and of c's hardware id that have not ended and
// starting c's at at.
func (s *Store) AttachController(_ context.Context, id int64, c connector.StoredController, at time.Time) (bool, error) {
	return s.changeDoor(id, func(d *connector.StoredDoor) error {
		if s.hardwareTaken(c.HardwareID, id) {
			return errDuplicate
		}
		d.Controller = controllerCopy(&c)
		s.endPeriods(at, func(p connector.StoredControllerPeriod) bool { return p.DoorID == id || p.HardwareID == c.HardwareID })
		s.periods = append(slices.Clone(s.periods), connector.StoredControllerPeriod{DoorID: id, HardwareID: c.HardwareID, StartedAt: at})
		return nil
	})
}

// SetController stores c's connection and state over the door's
// controller, keeping its hardware id.
func (s *Store) SetController(_ context.Context, id int64, c connector.StoredController) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.doors[id]
	if !ok || d.Controller == nil {
		return false, nil
	}
	c.HardwareID = d.Controller.HardwareID
	d.Controller = controllerCopy(&c)
	s.doors[id] = d
	return true, nil
}

// DetachController takes the door's controller off it and ends its period
// that has not ended at at.
func (s *Store) DetachController(_ context.Context, id int64, at time.Time) (bool, error) {
	return s.changeDoor(id, func(d *connector.StoredDoor) error {
		d.Controller = nil
		s.endPeriods(at, func(p connector.StoredControllerPeriod) bool { return p.DoorID == id })
		return nil
	})
}

// endPeriods ends at at every period that has not ended and that match
// holds for. The caller holds s.mu.
func (s *Store) endPeriods(at time.Time, match func(connector.StoredControllerPeriod) bool) {
	periods := slices.Clone(s.periods)
	for i, p := range periods {
		if p.EndedAt == nil && match(p) {
			periods[i].EndedAt = &at
		}
	}
	s.periods = periods
}

// HardwarePeriods returns the periods of hardwareID, the latest to start
// first and among equal starts the one stored later first.
func (s *Store) HardwarePeriods(_ context.Context, hardwareID string) ([]connector.StoredControllerPeriod, error) {
	return s.periodsWhere(func(p connector.StoredControllerPeriod) bool { return p.HardwareID == hardwareID }), nil
}

// DoorPeriods returns the periods of the door with id, the latest to start
// first and among equal starts the one stored later first.
func (s *Store) DoorPeriods(_ context.Context, id int64) ([]connector.StoredControllerPeriod, error) {
	return s.periodsWhere(func(p connector.StoredControllerPeriod) bool { return p.DoorID == id }), nil
}

// periodsWhere returns the periods match holds for, the latest to start
// first and among equal starts the one stored later first.
func (s *Store) periodsWhere(match func(connector.StoredControllerPeriod) bool) []connector.StoredControllerPeriod {
	s.mu.Lock()
	defer s.mu.Unlock()
	periods := []connector.StoredControllerPeriod{}
	for _, p := range slices.Backward(s.periods) {
		if match(p) {
			p.EndedAt = clone(p.EndedAt)
			periods = append(periods, p)
		}
	}
	slices.SortStableFunc(periods, func(a, b connector.StoredControllerPeriod) int { return b.StartedAt.Compare(a.StartedAt) })
	return periods
}

// SetDoorState stores st as what the door's controller last told.
func (s *Store) SetDoorState(_ context.Context, id int64, st connector.StoredDoorState) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.doors[id]
	if !ok || d.Controller == nil {
		return false, nil
	}
	c := controllerCopy(d.Controller)
	c.StoredDoorState = stateCopy(st)
	d.Controller = c
	s.doors[id] = d
	return true, nil
}

// SetDoorFirmware makes firmwareID the firmware the door runs instead of
// the default.
func (s *Store) SetDoorFirmware(_ context.Context, id int64, firmwareID *int64) (bool, error) {
	return s.changeDoor(id, func(d *connector.StoredDoor) error {
		if firmwareID != nil {
			if _, ok := s.firmware[*firmwareID]; !ok {
				return errNoReference
			}
		}
		d.FirmwareID = clone(firmwareID)
		return nil
	})
}

// SetDoorConfig stores config as the door's configuration overrides.
func (s *Store) SetDoorConfig(_ context.Context, id int64, config map[string]string) (bool, error) {
	if config == nil {
		return false, errNil
	}
	return s.changeDoor(id, func(d *connector.StoredDoor) error {
		d.Config = maps.Clone(config)
		return nil
	})
}

// SetSentConfig stores sent as the configuration the door was last sent.
func (s *Store) SetSentConfig(_ context.Context, id int64, sent connector.StoredSentConfig) (bool, error) {
	return s.changeDoor(id, func(d *connector.StoredDoor) error {
		d.SentConfig = &sent
		return nil
	})
}

// FirmwareVersions counts the doors that are not deleted by the firmware
// version their controller last reported.
func (s *Store) FirmwareVersions(_ context.Context) ([]connector.StoredVersionCount, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	counts := map[string]int{}
	for _, d := range s.doors {
		if d.DeletedAt == nil && d.Controller != nil {
			counts[d.Controller.FirmwareVersion]++
		}
	}
	versions := []connector.StoredVersionCount{}
	for version, doors := range counts {
		versions = append(versions, connector.StoredVersionCount{Version: version, Doors: doors})
	}
	slices.SortFunc(versions, func(x, y connector.StoredVersionCount) int {
		if c := cmp.Compare(y.Doors, x.Doors); c != 0 {
			return c
		}
		return strings.Compare(x.Version, y.Version)
	})
	return versions, nil
}
