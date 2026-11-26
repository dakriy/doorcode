package entrypoint_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/dakriy/doorcode/internal/testsupport"
)

func TestApprovingAControllerAsAnExistingDoorStartsItsPeriod(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b := brokerSite(t, f)
	createDoor(t, b, `{"name":"Dock"}`)

	approveAt(t, f, a, b, "a4cf12f00e3b", "1", "2026-01-05T09:30:00Z")

	want := []testsupport.Period{{DoorID: 1, HardwareID: "a4cf12f00e3b", From: "2026-01-05T09:30:00Z"}}
	if diff := cmp.Diff(want, f.StoreStub.ControllerPeriods()); diff != "" {
		t.Errorf("periods (-want +got):\n%s", diff)
	}
}

func TestReapprovingAControllerAsItsOwnDoorStartsASecondPeriod(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b, _, _ := enrolledDoor(t, f)
	send(t, b, "POST", "/api/v1/doors/1/credentials/revoke", "", 204)

	approveAt(t, f, a, b, "A1", "1", "2026-01-05T10:00:00Z")

	want := []testsupport.Period{
		{DoorID: 1, HardwareID: "A1", From: "2026-01-05T09:00:00Z", Until: "2026-01-05T10:00:00Z"},
		{DoorID: 1, HardwareID: "A1", From: "2026-01-05T10:00:00Z"},
	}
	if diff := cmp.Diff(want, f.StoreStub.ControllerPeriods()); diff != "" {
		t.Errorf("periods (-want +got):\n%s", diff)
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

func TestApprovingAControllerAsAnotherDoorEndsItsPeriodOnTheDoorItWas(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	movedSite(t, f, "2", "1")

	want := []testsupport.Period{
		{DoorID: 2, HardwareID: "A1", From: "2026-01-05T09:00:00Z", Until: "2026-01-05T10:00:00Z"},
		{DoorID: 1, HardwareID: "A1", From: "2026-01-05T10:00:00Z"},
	}
	if diff := cmp.Diff(want, f.StoreStub.ControllerPeriods()); diff != "" {
		t.Errorf("periods (-want +got):\n%s", diff)
	}
}

func TestApprovingAnotherControllerAsADoorEndsThePeriodOfTheOneItHad(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, b, _, _ := enrolledDoor(t, f)

	approveAt(t, f, a, b, "B2", "1", "2026-01-05T10:00:00Z")

	want := []testsupport.Period{
		{DoorID: 1, HardwareID: "A1", From: "2026-01-05T09:00:00Z", Until: "2026-01-05T10:00:00Z"},
		{DoorID: 1, HardwareID: "B2", From: "2026-01-05T10:00:00Z"},
	}
	if diff := cmp.Diff(want, f.StoreStub.ControllerPeriods()); diff != "" {
		t.Errorf("periods (-want +got):\n%s", diff)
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

func TestRevokingADoorsCredentialsKeepsItsControllersPeriod(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	_, b, _, _ := enrolledDoor(t, f)
	f.ClockStub.Set("2026-01-05T10:00:00Z")

	send(t, b, "POST", "/api/v1/doors/1/credentials/revoke", "", 204)

	want := []testsupport.Period{{DoorID: 1, HardwareID: "A1", From: "2026-01-05T09:00:00Z"}}
	if diff := cmp.Diff(want, f.StoreStub.ControllerPeriods()); diff != "" {
		t.Errorf("periods (-want +got):\n%s", diff)
	}
}

func TestAControllerGoingOfflineKeepsItsPeriod(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	a, _, conn, _ := enrolledDoor(t, f)
	f.ClockStub.Set("2026-01-05T10:00:00Z")

	conn.Drop()
	run(t, a)

	want := []testsupport.Period{{DoorID: 1, HardwareID: "A1", From: "2026-01-05T09:00:00Z"}}
	if diff := cmp.Diff(want, f.StoreStub.ControllerPeriods()); diff != "" {
		t.Errorf("periods (-want +got):\n%s", diff)
	}
}

func TestDeletingADoorEndsItsControllersPeriodAndKeepsIt(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	_, b, _, _ := enrolledDoor(t, f)
	f.ClockStub.Set("2026-01-05T10:00:00Z")

	send(t, b, "DELETE", "/api/v1/doors/1", "", 204)
	send(t, b, "POST", "/api/v1/doors/1/restore", "", 204)

	want := []testsupport.Period{{DoorID: 1, HardwareID: "A1", From: "2026-01-05T09:00:00Z", Until: "2026-01-05T10:00:00Z"}}
	if diff := cmp.Diff(want, f.StoreStub.ControllerPeriods()); diff != "" {
		t.Errorf("periods (-want +got):\n%s", diff)
	}
}

func TestPurgingADoorRemovesOnlyItsPeriods(t *testing.T) {
	t.Parallel()
	f := testsupport.NewFactory()
	_, b := movedSite(t, f, "2", "1")

	send(t, b, "DELETE", "/api/v1/doors/2?force=true", "", 204)

	want := []testsupport.Period{{DoorID: 1, HardwareID: "A1", From: "2026-01-05T10:00:00Z"}}
	if diff := cmp.Diff(want, f.StoreStub.ControllerPeriods()); diff != "" {
		t.Errorf("periods (-want +got):\n%s", diff)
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
