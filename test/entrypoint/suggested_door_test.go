package entrypoint_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/dakriy/doorcode/internal/app"
	"github.com/dakriy/doorcode/internal/testsupport"
)

// suggestion is the hardware id of the first waiting controller the API
// lists and the door it suggests for it, nil when it suggests none.
func suggestion(b *testsupport.Browser) []any {
	body := b.Get("/api/v1/enrollments").Body
	return []any{testsupport.JSONAt(body, "/enrollments/0/hardware_id"), testsupport.JSONAt(body, "/enrollments/0/suggested_door_id")}
}

// approveAt approves the controller with hardware id hwid, connected and
// waiting, as the door whose id is doorID at an RFC 3339 time.
func approveAt(t *testing.T, f *testsupport.Factory, a *app.App, b *testsupport.Browser, hwid, doorID, at string) {
	t.Helper()
	f.ClockStub.Set(at)
	announced(t, f, a, hwid)
	send(t, b, "POST", "/api/v1/enrollments/"+hwid+"/approve", `{"door_id":`+doorID+`}`, 200)
}

// emptied deletes and restores the door whose id is id, which takes its
// controller off it and ends, and keeps, the controller's period on it.
func emptied(t *testing.T, b *testsupport.Browser, id string) {
	t.Helper()
	send(t, b, "DELETE", "/api/v1/doors/"+id, "", 204)
	send(t, b, "POST", "/api/v1/doors/"+id+"/restore", "", 204)
}

// twoDoorSite is brokerSite with the doors Beta (id 1) and Alpha (id 2),
// listed Alpha first.
func twoDoorSite(t *testing.T, f *testsupport.Factory) (*app.App, *testsupport.Browser) {
	t.Helper()
	a, b := brokerSite(t, f)
	createDoor(t, b, `{"name":"Beta"}`)
	createDoor(t, b, `{"name":"Alpha"}`)
	return a, b
}

// movedSite is twoDoorSite with the controller A1 approved as the door
// whose id is first at 09:00 and then as the door whose id is last at
// 10:00, so last is the door it was last.
func movedSite(t *testing.T, f *testsupport.Factory, first, last string) (*app.App, *testsupport.Browser) {
	t.Helper()
	a, b := twoDoorSite(t, f)
	approveAt(t, f, a, b, "A1", first, "2026-01-05T09:00:00Z")
	approveAt(t, f, a, b, "A1", last, "2026-01-05T10:00:00Z")
	return a, b
}

func TestAWaitingControllerIsSuggestedTheDoorItWasLast(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b, _, _ := enrolledDoor(t, f)
	emptied(t, b, "1")
	f.ClockStub.Set("2026-01-05T11:00:00Z")
	announced(t, f, a, "A1")

	got := b.Get("/api/v1/enrollments").Body

	want := `{"enrollments":[{"hardware_id":"A1","firmware_version":"1.4.2","signal":-61,"waiting_since":"2026-01-05T11:00:00Z",` +
		`"suggested_door_id":1}]}` + "\n"
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("enrollments (-want +got):\n%s", diff)
	}
}

func TestAWaitingControllerNoDoorHadIsSuggestedNone(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b, _, _ := enrolledDoor(t, f)
	emptied(t, b, "1")
	f.ClockStub.Set("2026-01-05T11:00:00Z")
	announced(t, f, a, "B2")

	got := b.Get("/api/v1/enrollments").Body

	want := `{"enrollments":[{"hardware_id":"B2","firmware_version":"1.4.2","signal":-61,"waiting_since":"2026-01-05T11:00:00Z"}]}` + "\n"
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("enrollments (-want +got):\n%s", diff)
	}
}

func TestAHardwareIDDifferingOnlyInCaseIsSuggestedNone(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b, _, _ := enrolledDoor(t, f)
	emptied(t, b, "1")
	announced(t, f, a, "a1")

	if diff := cmp.Diff([]any{"a1", nil}, suggestion(b)); diff != "" {
		t.Errorf("waiting hardware id, suggested door (-want +got):\n%s", diff)
	}
}

func TestTheLatestOfTwoDoorsAControllerWasIsSuggested(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ first, last string }{
		"when it is listed last":  {first: "2", last: "1"},
		"when it is listed first": {first: "1", last: "2"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := testsupport.NewFactory()
			a, b := movedSite(t, f, c.first, c.last)
			emptied(t, b, c.last)
			announced(t, f, a, "A1")

			if diff := cmp.Diff([]any{"A1", testsupport.JSON(c.last)}, suggestion(b)); diff != "" {
				t.Errorf("waiting hardware id, suggested door (-want +got):\n%s", diff)
			}
		})
	}
}

func TestTwoDoorsAControllerWasAtTheSameTimeSuggestNone(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b := twoDoorSite(t, f)
	approveAt(t, f, a, b, "A1", "2", "2026-01-05T09:00:00Z")
	approveAt(t, f, a, b, "A1", "1", "2026-01-05T09:00:00Z")
	emptied(t, b, "1")
	announced(t, f, a, "A1")

	if diff := cmp.Diff([]any{"A1", nil}, suggestion(b)); diff != "" {
		t.Errorf("waiting hardware id, suggested door (-want +got):\n%s", diff)
	}
}

func TestALatestDoorThatIsDeletedSuggestsNone(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b := movedSite(t, f, "2", "1")
	send(t, b, "DELETE", "/api/v1/doors/1", "", 204)
	announced(t, f, a, "A1")

	if diff := cmp.Diff([]any{"A1", nil}, suggestion(b)); diff != "" {
		t.Errorf("waiting hardware id, suggested door (-want +got):\n%s", diff)
	}
}

func TestALatestDoorWithAnotherControllerSuggestsNone(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b := movedSite(t, f, "2", "1")
	approveAt(t, f, a, b, "B2", "1", "2026-01-05T11:00:00Z")
	announced(t, f, a, "A1")

	if diff := cmp.Diff([]any{"A1", nil}, suggestion(b)); diff != "" {
		t.Errorf("waiting hardware id, suggested door (-want +got):\n%s", diff)
	}
}

func TestADoorWhoseControllerIsTheWaitingControllerIsSuggested(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b, _, _ := enrolledDoor(t, f)
	send(t, b, "POST", "/api/v1/doors/1/credentials/revoke", "", 204)
	announced(t, f, a, "A1")

	got := []any{testsupport.JSONString(b.Get("/api/v1/doors/1").Body, "/controller/hardware_id"), suggestion(b)}

	if diff := cmp.Diff([]any{"A1", []any{"A1", testsupport.JSON(`1`)}}, got); diff != "" {
		t.Errorf("door's controller, waiting hardware id and suggested door (-want +got):\n%s", diff)
	}
}

func TestApprovingAControllerWithASuggestedDoorStillNeedsADoor(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b, _, _ := enrolledDoor(t, f)
	emptied(t, b, "1")
	announced(t, f, a, "A1")

	got := b.PostJSON("/api/v1/enrollments/A1/approve", `{}`)

	after := []any{got.Status, testsupport.JSONAt(b.Get("/api/v1/doors/1").Body, "/controller"), suggestion(b)}
	if diff := cmp.Diff([]any{400, nil, []any{"A1", testsupport.JSON(`1`)}}, after); diff != "" {
		t.Errorf("status, door's controller, waiting hardware id and suggested door (-want +got):\n%s", diff)
	}
}

func TestListingEnrollmentsFailsWhenDoorsCannotBeRead(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b := brokerSite(t, f)
	announced(t, f, a, "A1")
	f.StoreStub.FailDoors()

	got := b.Get("/api/v1/enrollments")

	if diff := cmp.Diff(500, got.Status); diff != "" {
		t.Errorf("status (-want +got):\n%s", diff)
	}
}

func TestTheDocumentDescribesASuggestedDoor(t *testing.T) {
	t.Parallel()
	doc := openAPIDocument(t)

	got := []any{
		testsupport.JSONAt(doc, "/components/schemas/EnrollmentView/properties/suggested_door_id"),
		testsupport.JSONAt(doc, "/components/schemas/EnrollmentView/required"),
		testsupport.JSONAt(doc, "/paths/~1enrollments/get/responses/200/description"),
	}

	want := testsupport.JSON(`[
		{"type": "integer", "description": "The id of the door this hardware id was most recently the controller of, suggested for approving it; absent when it was never a door's controller, when that door is deleted or has another controller now, or when it became the controller of two doors at the same time. The hardware id is the controller's own unchecked claim, so the suggestion approves nothing: approving still needs a door_id."},
		["hardware_id", "firmware_version", "signal", "waiting_since"],
		"Every waiting controller, each with the door suggested for it when there is one."
	]`)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("suggested door, required properties, list description (-want +got):\n%s", diff)
	}
}

// returned is enrolledDoor on a site in Europe/Berlin with the door Dock
// created and the controller A1 back waiting after its door Lobby lost it
// at 10:30 UTC, so Lobby is suggested for it, listed after Dock.
func returned(t *testing.T, f *testsupport.Factory) *testsupport.Browser {
	t.Helper()
	a, b, _, _ := enrolledDoor(t, f)
	putSetting(t, b, "site_timezone", "Europe/Berlin")
	createDoor(t, b, `{"name":"Dock"}`)
	f.ClockStub.Set("2026-01-05T10:30:00Z")
	emptied(t, b, "1")
	announced(t, f, a, "A1")
	return b
}

// lobbyHint is what the approval form says of choosing Lobby for A1 once
// Lobby lost it at 10:30 UTC.
const lobbyHint = "Chosen because this controller was Lobby's until Mon 5 Jan 2026 11:30, going by the hardware id it reports."

func TestApprovalPageChoosesTheSuggestedDoorAndSaysWhy(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	b := returned(t, f)

	page := testsupport.ParsePage(b.Get("/admin/enrollments/A1").Body)

	got := []any{page.Options["door_id"], page.Descriptions["door_id"]}
	want := []any{[]string{"Dock", "Lobby (selected)"}, lobbyHint}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("door options, door description (-want +got):\n%s", diff)
	}
}

func TestApprovalPageOfAControllerItsDoorStillHasSaysItStillIs(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b, _, _ := enrolledDoor(t, f)
	send(t, b, "POST", "/api/v1/doors/1/credentials/revoke", "", 204)
	announced(t, f, a, "A1")

	got := testsupport.ParsePage(b.Get("/admin/enrollments/A1").Body).Descriptions["door_id"]

	want := "Chosen because this controller is still Lobby's, going by the hardware id it reports."
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("door description (-want +got):\n%s", diff)
	}
}

func TestApprovalPageWithoutASuggestionChoosesNoDoor(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	b, _ := waiting(t, f)
	createDoor(t, b, `{"name":"Lobby"}`)
	createDoor(t, b, `{"name":"Dock"}`)

	got := testsupport.ParsePage(b.Get("/admin/enrollments/A1").Body).Options

	if diff := cmp.Diff(map[string][]string{"door_id": {"Dock", "Lobby"}}, got); diff != "" {
		t.Errorf("options (-want +got):\n%s", diff)
	}
}

func TestRefusedApprovalFormStillSaysWhyTheSuggestedDoorIsChosen(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	b := returned(t, f)

	got := b.Post("/admin/enrollments/A1/door", "door_id", "99")

	page := testsupport.ParsePage(got.Body)
	want := []any{422, []string{"Dock", "Lobby (selected)"}, lobbyHint + " Choose one of the doors listed."}
	if diff := cmp.Diff(want, []any{got.Status, page.Options["door_id"], page.Descriptions["door_id"]}); diff != "" {
		t.Errorf("status, door options, door description (-want +got):\n%s", diff)
	}
}

func TestOpeningTheApprovalPageOfASuggestedDoorApprovesNothing(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	b := returned(t, f)
	b.Get("/admin/enrollments/A1")

	got := suggestion(b)

	if diff := cmp.Diff([]any{"A1", testsupport.JSON(`1`)}, got); diff != "" {
		t.Errorf("waiting controller, suggested door (-want +got):\n%s", diff)
	}
}

func TestAControllerReapprovedAsItsOwnDoorAtOnceIsStillSuggestedIt(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b, _, _ := enrolledDoor(t, f)
	send(t, b, "POST", "/api/v1/doors/1/credentials/revoke", "", 204)
	approveAt(t, f, a, b, "A1", "1", testsupport.DefaultNow)
	send(t, b, "POST", "/api/v1/doors/1/credentials/revoke", "", 204)
	announced(t, f, a, "A1")

	got := []any{len(f.StoreStub.ControllerPeriods()), suggestion(b)}

	if diff := cmp.Diff([]any{2, []any{"A1", testsupport.JSON(`1`)}}, got); diff != "" {
		t.Errorf("periods, waiting hardware id and suggested door (-want +got):\n%s", diff)
	}
}

func TestAControllerWhoseDoorHasAnotherControllerIsSuggestedNone(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b, _, _ := enrolledDoor(t, f)
	approveAt(t, f, a, b, "B2", "1", "2026-01-05T10:00:00Z")

	announced(t, f, a, "A1")

	if diff := cmp.Diff([]any{"A1", nil}, suggestion(b)); diff != "" {
		t.Errorf("waiting hardware id, suggested door (-want +got):\n%s", diff)
	}
}

func TestListingEnrollmentsFailsWhenControllerPeriodsCannotBeRead(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b := brokerSite(t, f)
	announced(t, f, a, "A1")
	f.StoreStub.FailControllerPeriods()

	got := b.Get("/api/v1/enrollments")

	if diff := cmp.Diff(500, got.Status); diff != "" {
		t.Errorf("status (-want +got):\n%s", diff)
	}
}

func TestApprovalPageFailsWhenControllerPeriodsCannotBeRead(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	b, _ := waiting(t, f)
	f.StoreStub.FailControllerPeriods()

	got := b.Get("/admin/enrollments/A1")

	if diff := cmp.Diff(500, got.Status); diff != "" {
		t.Errorf("status (-want +got):\n%s", diff)
	}
}
