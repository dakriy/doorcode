//go:build slow

package connector_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/dakriy/doorcode/internal/connector"
)

// mustHardwarePeriods is every controller period of hardwareID store
// holds.
func mustHardwarePeriods(t *testing.T, store connector.Store, hardwareID string) []connector.StoredControllerPeriod {
	t.Helper()
	periods, err := store.HardwarePeriods(context.Background(), hardwareID)
	if err != nil {
		t.Fatal(err)
	}
	return periods
}

// mustDoorPeriods is every controller period of the door whose id is id
// store holds.
func mustDoorPeriods(t *testing.T, store connector.Store, id int64) []connector.StoredControllerPeriod {
	t.Helper()
	periods, err := store.DoorPeriods(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return periods
}

// attachedAt is the controller with hardware id hwid as it becomes a
// door's controller at since.
func attachedAt(hwid string, since time.Time) *connector.StoredController {
	c := controllerOf(hwid)
	c.Since = since
	return c
}

func TestStoreStartsAPeriodForEachControllerItAttaches(t *testing.T) {
	for _, impl := range storeImpls {
		t.Run(impl.name, func(t *testing.T) {
			store := migrated(t, impl)
			id := mustCreateDoor(t, store, plainDoor("Lobby"))

			mustAttachController(t, store, id, controllerOf("A1"))

			want := []any{[]connector.StoredControllerPeriod{{DoorID: id, HardwareID: "A1", From: controllerSince}}, controllerSince}
			if diff := cmp.Diff(want, []any{mustHardwarePeriods(t, store, "A1"), mustDoor(t, store, id).Controller.Since}); diff != "" {
				t.Errorf("A1's periods, controller since (-want +got):\n%s", diff)
			}
		})
	}
}

func TestStoreEndsTheDoorsPeriodWhenAnotherControllerIsAttached(t *testing.T) {
	for _, impl := range storeImpls {
		t.Run(impl.name, func(t *testing.T) {
			store := migrated(t, impl)
			id := mustCreateDoor(t, store, plainDoor("Lobby"))
			mustAttachController(t, store, id, controllerOf("A1"))

			mustAttachController(t, store, id, attachedAt("B2", controllerSeen))

			want := []any{
				[]connector.StoredControllerPeriod{{DoorID: id, HardwareID: "A1", From: controllerSince, Until: &controllerSeen}},
				[]connector.StoredControllerPeriod{{DoorID: id, HardwareID: "B2", From: controllerSeen}},
				controllerSeen,
			}
			got := []any{mustHardwarePeriods(t, store, "A1"), mustHardwarePeriods(t, store, "B2"), mustDoor(t, store, id).Controller.Since}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("A1's periods, B2's periods, controller since (-want +got):\n%s", diff)
			}
		})
	}
}

func TestStoreEndsAControllersPeriodOnAnotherDoorWhenItIsAttached(t *testing.T) {
	ctx := context.Background()
	store, conn := migratedTo(t, 37)
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	// Dock has a period of A1 that has not ended but no controller, as a
	// database edited or restored by hand could hold.
	exec(t, conn,
		`insert into doors (name, location, notes, public, created_at) values ('Lobby', '', '', true, now()), ('Dock', '', '', true, now())`,
		`insert into door_controller_periods (door_id, hardware_id, started_at) values (2, 'A1', '2026-01-05T08:00:00Z')`,
	)

	mustAttachController(t, store, 1, controllerOf("A1"))

	want := []connector.StoredControllerPeriod{
		{DoorID: 1, HardwareID: "A1", From: controllerSince},
		{DoorID: 2, HardwareID: "A1", From: controllerSince.Add(-time.Hour), Until: &controllerSince},
	}
	if diff := cmp.Diff(want, mustHardwarePeriods(t, store, "A1")); diff != "" {
		t.Errorf("A1's periods (-want +got):\n%s", diff)
	}
}

func TestStoreStartsASecondPeriodWhenAControllerIsAttachedToItsOwnDoorAgain(t *testing.T) {
	for _, impl := range storeImpls {
		t.Run(impl.name, func(t *testing.T) {
			store := migrated(t, impl)
			id := mustCreateDoor(t, store, plainDoor("Lobby"))
			mustAttachController(t, store, id, controllerOf("A1"))

			mustAttachController(t, store, id, attachedAt("A1", controllerSeen))

			want := []connector.StoredControllerPeriod{
				{DoorID: id, HardwareID: "A1", From: controllerSeen},
				{DoorID: id, HardwareID: "A1", From: controllerSince, Until: &controllerSeen},
			}
			if diff := cmp.Diff(want, mustHardwarePeriods(t, store, "A1")); diff != "" {
				t.Errorf("A1's periods (-want +got):\n%s", diff)
			}
		})
	}
}

func TestStoreListsPeriodsStartedAtTheSameTimeTheLaterStoredFirst(t *testing.T) {
	for _, impl := range storeImpls {
		t.Run(impl.name, func(t *testing.T) {
			store := migrated(t, impl)
			lobby := mustCreateDoor(t, store, plainDoor("Lobby"))
			dock := mustCreateDoor(t, store, plainDoor("Dock"))
			mustAttachController(t, store, dock, controllerOf("A1"))
			if _, err := store.DetachController(context.Background(), dock, controllerSince); err != nil {
				t.Fatal(err)
			}

			mustAttachController(t, store, lobby, controllerOf("A1"))

			want := []connector.StoredControllerPeriod{
				{DoorID: lobby, HardwareID: "A1", From: controllerSince},
				{DoorID: dock, HardwareID: "A1", From: controllerSince, Until: &controllerSince},
			}
			if diff := cmp.Diff(want, mustHardwarePeriods(t, store, "A1")); diff != "" {
				t.Errorf("A1's periods (-want +got):\n%s", diff)
			}
		})
	}
}

func TestStoreEndsTheDoorsPeriodWhenItsControllerIsDetached(t *testing.T) {
	for _, impl := range storeImpls {
		t.Run(impl.name, func(t *testing.T) {
			store := migrated(t, impl)
			lobby := mustCreateDoor(t, store, plainDoor("Lobby"))
			dock := mustCreateDoor(t, store, plainDoor("Dock"))
			mustAttachController(t, store, lobby, controllerOf("A1"))
			mustAttachController(t, store, dock, controllerOf("B2"))

			if _, err := store.DetachController(context.Background(), lobby, controllerSeen); err != nil {
				t.Fatal(err)
			}

			want := []any{
				[]connector.StoredControllerPeriod{{DoorID: lobby, HardwareID: "A1", From: controllerSince, Until: &controllerSeen}},
				[]connector.StoredControllerPeriod{{DoorID: dock, HardwareID: "B2", From: controllerSince}},
			}
			if diff := cmp.Diff(want, []any{mustHardwarePeriods(t, store, "A1"), mustHardwarePeriods(t, store, "B2")}); diff != "" {
				t.Errorf("A1's periods, B2's periods (-want +got):\n%s", diff)
			}
		})
	}
}

func TestStoreKeepsPeriodsWhenAControllerIsSetAndItsDoorUpdatedAndDeleted(t *testing.T) {
	for _, impl := range storeImpls {
		t.Run(impl.name, func(t *testing.T) {
			ctx := context.Background()
			store := migrated(t, impl)
			id := mustCreateDoor(t, store, plainDoor("Lobby"))
			mustAttachController(t, store, id, controllerOf("A1"))
			offline := controllerOf("A1")
			offline.Online = false
			d := plainDoor("Front")
			d.ID = id

			_, setErr := store.SetController(ctx, id, *offline)
			_, updateErr := store.UpdateDoor(ctx, d)
			_, deleteErr := store.SetDoorDeleted(ctx, id, &controllerSeen)

			want := []any{[]connector.StoredControllerPeriod{{DoorID: id, HardwareID: "A1", From: controllerSince}}, nil, nil, nil}
			if diff := cmp.Diff(want, []any{mustHardwarePeriods(t, store, "A1"), setErr, updateErr, deleteErr}); diff != "" {
				t.Errorf("A1's periods, set, update, delete errors (-want +got):\n%s", diff)
			}
		})
	}
}

func TestStoreComparesHardwareIDsOfPeriodsExactly(t *testing.T) {
	for _, impl := range storeImpls {
		t.Run(impl.name, func(t *testing.T) {
			store := migrated(t, impl)
			id := mustCreateDoor(t, store, plainDoor("Lobby"))
			mustAttachController(t, store, id, controllerOf("a1"))

			got := []any{len(mustHardwarePeriods(t, store, "a1")), mustHardwarePeriods(t, store, "A1")}

			if diff := cmp.Diff([]any{1, []connector.StoredControllerPeriod{}}, got); diff != "" {
				t.Errorf("a1's period count, A1's periods (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSchemaRefusesASecondPeriodThatHasNotEndedForADoorOrAHardwareID(t *testing.T) {
	ctx := context.Background()
	_, conn := migratedTo(t, 37)
	exec(t, conn,
		`insert into doors (name, location, notes, public, created_at) values ('Lobby', '', '', true, now()), ('Dock', '', '', true, now())`,
		`insert into door_controller_periods (door_id, hardware_id, started_at, ended_at) values
			(1, 'a1', '2026-03-01T08:00:00Z', '2026-03-01T09:00:00Z'),
			(1, 'b2', '2026-03-01T09:00:00Z', '2026-03-01T10:00:00Z'),
			(1, 'a1', '2026-03-01T10:00:00Z', null)`,
	)

	_, sameDoor := conn.Exec(ctx, `insert into door_controller_periods (door_id, hardware_id, started_at) values (1, 'c3', '2026-03-01T11:00:00Z')`)
	_, sameHardware := conn.Exec(ctx, `insert into door_controller_periods (door_id, hardware_id, started_at) values (2, 'a1', '2026-03-01T11:00:00Z')`)
	_, other := conn.Exec(ctx, `insert into door_controller_periods (door_id, hardware_id, started_at) values (2, 'b2', '2026-03-01T11:00:00Z')`)

	got := []any{sameDoor != nil, sameHardware != nil, other}
	if diff := cmp.Diff([]any{true, true, nil}, got); diff != "" {
		t.Errorf("same door refused, same hardware refused, other error (-want +got):\n%s", diff)
	}
}

func TestMigrationStartsAPeriodForEachControllerFromWhenItWasApproved(t *testing.T) {
	ctx := context.Background()
	store, conn := migratedTo(t, 36)
	exec(t, conn,
		`insert into doors (name, location, notes, public, created_at) values
			('Approved', '', '', true, now()), ('Rotated', '', '', true, now()), ('Unissued', '', '', true, now()), ('Bare', '', '', true, now())`,
		`insert into door_controllers (door_id, hardware_id, firmware_version, signal, online, last_seen_at) values
			(1, 'a1', '1.4.2', -61, true, '2026-03-02T12:00:00Z'),
			(2, 'b2', '1.4.2', -61, true, '2026-03-02T12:00:00Z'),
			(3, 'c3', '1.4.2', -61, false, '2026-03-02T12:00:00Z')`,
		// Door 1 was approved, revoked, and approved again; door 2 was
		// approved, rotated once, and is waiting on a second rotation.
		`insert into door_credentials (door_id, username, issued_at, used_at, revoked_at) values
			(1, 'door-1-a', '2026-03-01T08:00:00Z', '2026-03-01T08:01:00Z', '2026-03-01T09:00:00Z'),
			(1, 'door-1-b', '2026-03-01T10:00:00Z', '2026-03-01T10:01:00Z', null),
			(2, 'door-2-a', '2026-03-01T08:00:00Z', '2026-03-01T08:01:00Z', '2026-03-01T11:01:00Z'),
			(2, 'door-2-b', '2026-03-01T11:00:00Z', '2026-03-01T11:01:00Z', null),
			(2, 'door-2-c', '2026-03-02T11:00:00Z', null, null)`,
	)

	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	reapproved := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	want := []any{
		[]connector.StoredControllerPeriod{{DoorID: 1, HardwareID: "a1", From: reapproved}},
		[]connector.StoredControllerPeriod{{DoorID: 2, HardwareID: "b2", From: time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)}},
		[]connector.StoredControllerPeriod{{DoorID: 3, HardwareID: "c3", From: time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC)}},
		reapproved,
		(*connector.StoredController)(nil),
	}
	got := []any{mustHardwarePeriods(t, store, "a1"), mustHardwarePeriods(t, store, "b2"), mustHardwarePeriods(t, store, "c3"),
		mustDoor(t, store, 1).Controller.Since, mustDoor(t, store, 4).Controller}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("approved, rotated, unissued doors' periods, approved controller's since, bare door's controller (-want +got):\n%s", diff)
	}
}

func TestStoreListsADoorsPeriodsLatestFirstAndOnlyItsOwn(t *testing.T) {
	for _, impl := range storeImpls {
		t.Run(impl.name, func(t *testing.T) {
			store := migrated(t, impl)
			lobby := mustCreateDoor(t, store, plainDoor("Lobby"))
			dock := mustCreateDoor(t, store, plainDoor("Dock"))
			mustAttachController(t, store, lobby, controllerOf("A1"))
			mustAttachController(t, store, dock, controllerOf("C3"))
			mustAttachController(t, store, lobby, attachedAt("B2", controllerSeen))

			got := []any{mustDoorPeriods(t, store, lobby), mustDoorPeriods(t, store, dock+1)}

			want := []any{
				[]connector.StoredControllerPeriod{
					{DoorID: lobby, HardwareID: "B2", From: controllerSeen},
					{DoorID: lobby, HardwareID: "A1", From: controllerSince, Until: &controllerSeen},
				},
				[]connector.StoredControllerPeriod{},
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("Lobby's periods, a missing door's periods (-want +got):\n%s", diff)
			}
		})
	}
}

func TestStoreListsADoorsPeriodsStartedAtTheSameTimeTheLaterStoredFirst(t *testing.T) {
	for _, impl := range storeImpls {
		t.Run(impl.name, func(t *testing.T) {
			store := migrated(t, impl)
			id := mustCreateDoor(t, store, plainDoor("Lobby"))
			mustAttachController(t, store, id, controllerOf("A1"))

			mustAttachController(t, store, id, controllerOf("B2"))

			want := []connector.StoredControllerPeriod{
				{DoorID: id, HardwareID: "B2", From: controllerSince},
				{DoorID: id, HardwareID: "A1", From: controllerSince, Until: &controllerSince},
			}
			if diff := cmp.Diff(want, mustDoorPeriods(t, store, id)); diff != "" {
				t.Errorf("Lobby's periods (-want +got):\n%s", diff)
			}
		})
	}
}
