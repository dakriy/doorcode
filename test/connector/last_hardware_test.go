//go:build slow

package connector_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/dakriy/doorcode/internal/connector"
)

func TestStoreKeepsTheControllerADoorLastHad(t *testing.T) {
	for _, impl := range storeImpls {
		t.Run(impl.name, func(t *testing.T) {
			store := migrated(t, impl)
			id := mustCreateDoor(t, store, plainDoor("Lobby"))
			mustCreateDoor(t, store, plainDoor("Dock"))
			mustSetController(t, store, id, controllerOf("A1"))
			doors, err := store.Doors(context.Background())
			if err != nil {
				t.Fatal(err)
			}

			want := []*connector.StoredLastHardware{{HardwareID: "A1", At: controllerSince}, nil, {HardwareID: "A1", At: controllerSince}}
			got := []*connector.StoredLastHardware{mustDoor(t, store, id).LastHardware, doors[0].LastHardware, doors[1].LastHardware}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("door, Dock, Lobby last hardware (-want +got):\n%s", diff)
			}
		})
	}
}

func TestStoreMakesEachNewControllerTheOneADoorLastHad(t *testing.T) {
	for _, impl := range storeImpls {
		t.Run(impl.name, func(t *testing.T) {
			store := migrated(t, impl)
			id := mustCreateDoor(t, store, plainDoor("Lobby"))
			mustSetController(t, store, id, controllerOf("A1"))
			next := controllerOf("B2")
			next.Since = controllerSeen.Add(time.Hour)

			mustSetController(t, store, id, next)

			d := mustDoor(t, store, id)
			want := []any{&connector.StoredLastHardware{HardwareID: "B2", At: next.Since}, next.Since}
			if diff := cmp.Diff(want, []any{d.LastHardware, d.Controller.Since}); diff != "" {
				t.Errorf("last hardware, controller since (-want +got):\n%s", diff)
			}
		})
	}
}

func TestStoreKeepsTheControllerADoorLastHadOnceItIsTakenOffUpdatedAndDeleted(t *testing.T) {
	for _, impl := range storeImpls {
		t.Run(impl.name, func(t *testing.T) {
			ctx := context.Background()
			store := migrated(t, impl)
			id := mustCreateDoor(t, store, plainDoor("Lobby"))
			mustSetController(t, store, id, controllerOf("A1"))
			mustSetController(t, store, id, nil)
			d := plainDoor("Front")
			d.ID, d.LastHardware = id, &connector.StoredLastHardware{HardwareID: "Z9", At: controllerSeen}

			_, updateErr := store.UpdateDoor(ctx, d)
			deleted := controllerSeen.Add(time.Hour)
			_, deleteErr := store.SetDoorDeleted(ctx, id, &deleted)

			want := []any{&connector.StoredLastHardware{HardwareID: "A1", At: controllerSince}, nil, nil}
			if diff := cmp.Diff(want, []any{mustDoor(t, store, id).LastHardware, updateErr, deleteErr}); diff != "" {
				t.Errorf("last hardware, update error, delete error (-want +got):\n%s", diff)
			}
		})
	}
}

func TestStoreGivesANewDoorNoControllerItLastHad(t *testing.T) {
	for _, impl := range storeImpls {
		t.Run(impl.name, func(t *testing.T) {
			d := plainDoor("Lobby")
			d.LastHardware = &connector.StoredLastHardware{HardwareID: "A1", At: controllerSince}
			store := migrated(t, impl)

			id := mustCreateDoor(t, store, d)

			if diff := cmp.Diff((*connector.StoredLastHardware)(nil), mustDoor(t, store, id).LastHardware); diff != "" {
				t.Errorf("last hardware (-want +got):\n%s", diff)
			}
		})
	}
}

func TestMigrationGivesEachDoorWithAControllerItsHardwareIDFromWhenItWasApproved(t *testing.T) {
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

	at := func(s string) time.Time {
		parsed, _ := time.Parse(time.RFC3339, s)
		return parsed
	}
	want := []any{
		&connector.StoredLastHardware{HardwareID: "a1", At: at("2026-03-01T10:00:00Z")},
		&connector.StoredLastHardware{HardwareID: "b2", At: at("2026-03-01T08:00:00Z")},
		&connector.StoredLastHardware{HardwareID: "c3", At: at("2026-03-02T12:00:00Z")},
		(*connector.StoredLastHardware)(nil),
		at("2026-03-01T10:00:00Z"),
	}
	got := []any{mustDoor(t, store, 1).LastHardware, mustDoor(t, store, 2).LastHardware, mustDoor(t, store, 3).LastHardware,
		mustDoor(t, store, 4).LastHardware, mustDoor(t, store, 1).Controller.Since}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("approved, rotated, unissued, bare doors' last hardware, approved controller's since (-want +got):\n%s", diff)
	}
}
