package entrypoint_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/dakriy/doorcode/internal/testsupport"
)

// controllersOf is the body of the list of the controllers the door whose
// id is id has had, as c's user reads it.
func controllersOf(t *testing.T, c *testsupport.Browser, id string) any {
	t.Helper()
	return testsupport.JSON(send(t, c, "GET", "/api/v1/doors/"+id+"/controllers", "", 200).Body)
}

func TestAControllerReapprovedAsItsOwnDoorIsListedOnceForEachPeriod(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b, _, _ := enrolledDoor(t, f)
	send(t, b, "POST", "/api/v1/doors/1/credentials/revoke", "", 204)
	approveAt(t, f, a, b, "A1", "1", "2026-01-05T10:00:00Z")

	got := controllersOf(t, b, "1")

	want := testsupport.JSON(`{"controllers":[
		{"hardware_id":"A1","started_at":"2026-01-05T10:00:00Z"},
		{"hardware_id":"A1","started_at":"2026-01-05T09:00:00Z","ended_at":"2026-01-05T10:00:00Z"}]}`)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("controllers (-want +got):\n%s", diff)
	}
}

func TestAControllerApprovedAsAnotherDoorIsListedOnEachDoorForItsPeriodThere(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	_, b := movedSite(t, f, "2", "1")

	got := []any{controllersOf(t, b, "2"), controllersOf(t, b, "1")}

	want := []any{
		testsupport.JSON(`{"controllers":[{"hardware_id":"A1","started_at":"2026-01-05T09:00:00Z","ended_at":"2026-01-05T10:00:00Z"}]}`),
		testsupport.JSON(`{"controllers":[{"hardware_id":"A1","started_at":"2026-01-05T10:00:00Z"}]}`),
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Alpha's controllers, Beta's controllers (-want +got):\n%s", diff)
	}
}

func TestADoorGivenAnotherControllerListsItBeforeTheOneItHad(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b, _, _ := enrolledDoor(t, f)
	approveAt(t, f, a, b, "B2", "1", "2026-01-05T10:00:00Z")

	got := controllersOf(t, b, "1")

	want := testsupport.JSON(`{"controllers":[
		{"hardware_id":"B2","started_at":"2026-01-05T10:00:00Z"},
		{"hardware_id":"A1","started_at":"2026-01-05T09:00:00Z","ended_at":"2026-01-05T10:00:00Z"}]}`)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("controllers (-want +got):\n%s", diff)
	}
}

func TestADeletedDoorStillListsItsControllers(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	_, b, _, _ := enrolledDoor(t, f)
	f.ClockStub.Set("2026-01-05T10:00:00Z")
	send(t, b, "DELETE", "/api/v1/doors/1", "", 204)

	got := controllersOf(t, b, "1")

	want := testsupport.JSON(`{"controllers":[{"hardware_id":"A1","started_at":"2026-01-05T09:00:00Z","ended_at":"2026-01-05T10:00:00Z"}]}`)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("controllers (-want +got):\n%s", diff)
	}
}

func TestADoorWhoseCredentialsAreRevokedListsItsControllerAsCurrent(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	_, b, _, _ := enrolledDoor(t, f)
	f.ClockStub.Set("2026-01-05T10:00:00Z")
	send(t, b, "POST", "/api/v1/doors/1/credentials/revoke", "", 204)

	got := controllersOf(t, b, "1")

	want := testsupport.JSON(`{"controllers":[{"hardware_id":"A1","started_at":"2026-01-05T09:00:00Z"}]}`)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("controllers (-want +got):\n%s", diff)
	}
}

func TestADoorThatNeverHadAControllerListsAnEmptyList(t *testing.T) {
	t.Parallel()
	b := signedInAdmin(t, testsupport.NewFactory())
	createDoor(t, b, frontDoor)

	got := controllersOf(t, b, "1")

	if diff := cmp.Diff(testsupport.JSON(`{"controllers":[]}`), got); diff != "" {
		t.Errorf("controllers (-want +got):\n%s", diff)
	}
}

func TestControllersOfAMissingDoorAreNotFound(t *testing.T) {
	t.Parallel()
	b := signedInAdmin(t, testsupport.NewFactory())

	got := b.Get("/api/v1/doors/9/controllers")

	if diff := cmp.Diff([]any{404, testsupport.JSON(`{"error":"no door has this id"}`)}, []any{got.Status, testsupport.JSON(got.Body)}); diff != "" {
		t.Errorf("status, body (-want +got):\n%s", diff)
	}
}

func TestListingADoorsControllersNeedsTheRolesOfReadingTheDoor(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		roles  string
		status int
	}{
		"a door commander":     {`["door-commander"]`, 403},
		"a manager of doors":   {`["manage-doors"]`, 200},
		"a viewer of the logs": {`["view-logs"]`, 403},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := testsupport.NewFactory()
			_, b, _, _ := enrolledDoor(t, f)
			holdingOnly(t, f, b, c.roles)

			got := []int{b.Get("/api/v1/doors/1/controllers").Status, b.Get("/api/v1/doors/1").Status}

			if diff := cmp.Diff([]int{c.status, c.status}, got); diff != "" {
				t.Errorf("controllers status, door status (-want +got):\n%s", diff)
			}
		})
	}
}

func TestListingADoorsControllersFailsWhenControllerPeriodsCannotBeRead(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	_, b, _, _ := enrolledDoor(t, f)
	f.StoreStub.FailControllerPeriods()

	got := b.Get("/api/v1/doors/1/controllers")

	if diff := cmp.Diff(500, got.Status); diff != "" {
		t.Errorf("status (-want +got):\n%s", diff)
	}
}

func TestOpenAPIDescribesADoorsControllers(t *testing.T) {
	t.Parallel()
	doc := openAPIDocument(t)

	got := []any{
		testsupport.JSONAt(doc, "/components/schemas/ControllerPeriodList"),
		testsupport.JSONAt(doc, "/components/schemas/ControllerPeriodView"),
		testsupport.JSONAt(doc, "/paths/~1doors~1{id}~1controllers/get/responses/200/description"),
	}

	want := testsupport.JSON(`[
		{"type": "object", "required": ["controllers"], "properties": {
			"controllers": {"type": "array", "items": {"$ref": "#/components/schemas/ControllerPeriodView"},
				"description": "Every period in which a controller was the door's controller, the latest to start first. A controller approved as the door again has a period for each approval."}}},
		{"type": "object", "required": ["hardware_id", "started_at"], "properties": {
			"hardware_id": {"type": "string", "description": "The hardware id the controller announced, as it announced it."},
			"started_at": {"type": "string", "format": "date-time", "description": "When the controller became the door's controller, on being approved as it."},
			"ended_at": {"type": "string", "format": "date-time", "description": "When it stopped being the door's controller: another controller was approved as the door, it was approved as another door, or it was taken off the door, as deleting the door does. Absent while it is the door's controller; revoking its credentials leaves it so."}}},
		"The door's controllers; a deleted door keeps them."
	]`)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("schemas, answer (-want +got):\n%s", diff)
	}
}

// controllerHistoryHead is the header row of a door page's controller
// history.
var controllerHistoryHead = []string{"Hardware id", "From", "Until"}

func TestTheControllerTabListsTheDoorsControllersLatestFirstInTheSiteTimezone(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b, _, _ := enrolledDoor(t, f)
	approveAt(t, f, a, b, "B2", "1", "2026-01-05T10:30:00Z")
	putSetting(t, b, "site_timezone", "Europe/Berlin")

	got := doorPage(t, b, "/admin/doors/1?tab=controller").Tables["Controller history"]

	want := [][]string{controllerHistoryHead,
		{"B2", "Mon 5 Jan 2026 11:30", "Current"},
		{"A1", "Mon 5 Jan 2026 10:00", "Mon 5 Jan 2026 11:30"}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("controller history (-want +got):\n%s", diff)
	}
}

func TestTheControllerTabOfADoorNoControllerWasApprovedAsSaysSo(t *testing.T) {
	t.Parallel()
	b := signedInAdmin(t, testsupport.NewFactory())
	createDoor(t, b, frontDoor)

	got := doorPage(t, b, "/admin/doors/1?tab=controller").Tables["Controller history"]

	want := [][]string{controllerHistoryHead,
		{"No controller has been approved as this door yet. Each one appears here once it is."}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("controller history (-want +got):\n%s", diff)
	}
}

func TestAFirmwareManagersControllerTabShowsTheFirmwareCardWhileControllerPeriodsCannotBeRead(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	_, b, _, _ := enrolledDoor(t, f)
	holdingOnly(t, f, b, `["manage-firmware"]`)
	f.StoreStub.FailControllerPeriods()

	got := b.Get("/admin/doors/1?tab=controller")

	want := []any{200, []string{"Firmware"}}
	if diff := cmp.Diff(want, []any{got.Status, testsupport.Headings(got.Body)}); diff != "" {
		t.Errorf("status, sections (-want +got):\n%s", diff)
	}
}

func TestDoorPageFailsWhenControllerPeriodsCannotBeRead(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	_, b, _, _ := enrolledDoor(t, f)
	f.StoreStub.FailControllerPeriods()

	if diff := cmp.Diff(500, b.Get("/admin/doors/1?tab=controller").Status); diff != "" {
		t.Errorf("status (-want +got):\n%s", diff)
	}
}
