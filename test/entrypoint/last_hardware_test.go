package entrypoint_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/dakriy/doorcode/internal/testsupport"
)

// doorHardware is the door's last hardware id and controller as the API
// shows them.
func doorHardware(b *testsupport.Browser, id string) []any {
	body := b.Get("/api/v1/doors/" + id).Body
	return []any{testsupport.JSONAt(body, "/last_hardware_id"), testsupport.JSONAt(body, "/controller/hardware_id")}
}

func TestApprovingAControllerAsAnExistingDoorMakesItTheDoorsLastHardwareID(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b := brokerSite(t, f)
	createDoor(t, b, `{"name":"Dock"}`)
	announce(t, f, "a4cf12f00e3b")
	run(t, a)

	send(t, b, "POST", "/api/v1/enrollments/a4cf12f00e3b/approve", `{"door_id":1}`, 200)

	if diff := cmp.Diff([]any{"a4cf12f00e3b", "a4cf12f00e3b"}, doorHardware(b, "1")); diff != "" {
		t.Errorf("last hardware id, controller (-want +got):\n%s", diff)
	}
}

func TestApprovingAnotherControllerAsADoorMakesItTheDoorsLastHardwareID(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b, _, _ := enrolledDoor(t, f)
	announce(t, f, "B2")
	run(t, a)

	send(t, b, "POST", "/api/v1/enrollments/B2/approve", `{"door_id":1}`, 200)

	if diff := cmp.Diff([]any{"B2", "B2"}, doorHardware(b, "1")); diff != "" {
		t.Errorf("last hardware id, controller (-want +got):\n%s", diff)
	}
}

func TestApprovingAControllerAsAnotherDoorLeavesTheDoorItWasItsHardwareID(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b, _, _ := enrolledDoor(t, f)
	createDoor(t, b, `{"name":"Dock"}`)
	announce(t, f, "A1")
	run(t, a)

	send(t, b, "POST", "/api/v1/enrollments/A1/approve", `{"door_id":2}`, 200)

	got := []any{doorHardware(b, "1"), doorHardware(b, "2")}
	if diff := cmp.Diff([]any{[]any{"A1", nil}, []any{"A1", "A1"}}, got); diff != "" {
		t.Errorf("first door, second door: last hardware id, controller (-want +got):\n%s", diff)
	}
}

func TestRevokingADoorsCredentialsKeepsItsLastHardwareID(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	_, b, _, _ := enrolledDoor(t, f)

	send(t, b, "POST", "/api/v1/doors/1/credentials/revoke", "", 204)

	if diff := cmp.Diff([]any{"A1", "A1"}, doorHardware(b, "1")); diff != "" {
		t.Errorf("last hardware id, controller (-want +got):\n%s", diff)
	}
}

func TestADoorsLastHardwareIDOutlastsItsControllerGoingOffline(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b, conn, _ := enrolledDoor(t, f)

	conn.Drop()
	run(t, a)

	if diff := cmp.Diff([]any{"A1", "A1"}, doorHardware(b, "1")); diff != "" {
		t.Errorf("last hardware id, controller (-want +got):\n%s", diff)
	}
}

func TestDeletingADoorKeepsItsLastHardwareIDButNotItsController(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	_, b, _, _ := enrolledDoor(t, f)

	send(t, b, "DELETE", "/api/v1/doors/1", "", 204)

	if diff := cmp.Diff([]any{"A1", nil}, doorHardware(b, "1")); diff != "" {
		t.Errorf("last hardware id, controller (-want +got):\n%s", diff)
	}
}

func TestRestoringADeletedDoorKeepsItsLastHardwareID(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	_, b, _, _ := enrolledDoor(t, f)
	send(t, b, "DELETE", "/api/v1/doors/1", "", 204)

	send(t, b, "POST", "/api/v1/doors/1/restore", "", 204)

	if diff := cmp.Diff([]any{"A1", nil}, doorHardware(b, "1")); diff != "" {
		t.Errorf("last hardware id, controller (-want +got):\n%s", diff)
	}
}

func TestTheDocumentDescribesADoorsLastHardwareID(t *testing.T) {
	t.Parallel()
	doc := openAPIDocument(t)

	got := []any{
		testsupport.JSONAt(doc, "/components/schemas/DoorView/properties/last_hardware_id"),
		testsupport.JSONAt(doc, "/components/schemas/DoorView/required"),
	}

	want := testsupport.JSON(`[
		{"type": "string", "description": "The hardware id of the controller the door last had, kept when its credentials are revoked, its controller is taken off it, or the door is deleted; absent until a controller is approved as the door."},
		["id", "name", "location", "notes", "public", "open_schedules", "zones", "created_at"]
	]`)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("last hardware id, required properties (-want +got):\n%s", diff)
	}
}
