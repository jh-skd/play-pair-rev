package trip_test

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
)

type fakeRepo struct {
	current     trip.Trip
	deleted     bool
	left        bool
	pinned      bool
	getErr      error
	leaveResult error
	coverAccess trip.CoverAccess
}

func (f *fakeRepo) CreateTrip(context.Context, string, string, string) (trip.Trip, error) {
	return trip.Trip{}, nil
}
func (f *fakeRepo) GetTrip(context.Context, string, string) (trip.Trip, error) {
	return f.current, f.getErr
}
func (f *fakeRepo) ListTrips(context.Context, string, int32, int32) ([]trip.Summary, error) {
	return nil, nil
}
func (f *fakeRepo) UpdateIdea(context.Context, string, string, int64, string) (trip.Trip, error) {
	return trip.Trip{}, nil
}
func (f *fakeRepo) PinTrip(context.Context, string, string) error   { f.pinned = true; return nil }
func (f *fakeRepo) UnpinTrip(context.Context, string, string) error { f.pinned = false; return nil }
func (f *fakeRepo) DeleteTrip(context.Context, string, string) error {
	f.deleted = true
	return nil
}
func (f *fakeRepo) LeaveTrip(context.Context, string, string) error {
	if f.leaveResult != nil {
		return f.leaveResult
	}
	f.left = true
	return nil
}
func (f *fakeRepo) GetTripCover(context.Context, string) (trip.Cover, error) {
	return trip.Cover{}, nil
}
func (f *fakeRepo) GetTripCoverByPublicID(context.Context, string) (trip.Cover, error) {
	return trip.Cover{}, nil
}
func (f *fakeRepo) UpsertTripCover(_ context.Context, cover trip.Cover) (trip.Cover, error) {
	return cover, nil
}
func (f *fakeRepo) DeleteTripCover(context.Context, string) error { return nil }
func (f *fakeRepo) CoverEditAccess(context.Context, string, string) (trip.CoverAccess, error) {
	return f.coverAccess, nil
}

func TestOwnerRemovesTripAndMemberLeaves(t *testing.T) {
	owner := &fakeRepo{current: trip.Trip{ID: "trip-a", OwnerID: "owner"}}
	removal, err := trip.New(owner).Remove(context.Background(), "owner", "trip-a")
	if err != nil || removal != trip.RemovalTrip || !owner.deleted {
		t.Fatalf("owner removal: %v %q deleted=%v", err, removal, owner.deleted)
	}

	member := &fakeRepo{current: trip.Trip{ID: "trip-a", OwnerID: "owner"}}
	removal, err = trip.New(member).Remove(context.Background(), "member", "trip-a")
	if err != nil || removal != trip.RemovalLeft || !member.left || member.deleted {
		t.Fatalf("member removal: %v %q left=%v deleted=%v", err, removal, member.left, member.deleted)
	}
}

func TestCoverSourceRulesAndEditPermission(t *testing.T) {
	repo := &fakeRepo{coverAccess: trip.CoverAccess{IsOwner: true}}
	service := trip.New(repo)
	data := base64.StdEncoding.EncodeToString([]byte("image"))
	if _, err := service.SaveCover(context.Background(), "owner", "trip-a", trip.CoverInput{
		ImageData: data, ContentType: "image/jpeg", SourceType: trip.CoverSourceSelf,
	}); err != nil {
		t.Fatalf("self cover without URL: %v", err)
	}
	if _, err := service.SaveCover(context.Background(), "owner", "trip-a", trip.CoverInput{
		ImageData: data, ContentType: "image/jpeg", SourceType: trip.CoverSourceThirdParty,
		SourceName: "Somewhere",
	}); err != fault.Invalid {
		t.Fatalf("third-party cover without URL: %v", err)
	}
	repo.coverAccess = trip.CoverAccess{IsOwner: false, Published: false}
	if _, err := service.SaveCover(context.Background(), "member", "trip-a", trip.CoverInput{
		ImageData: data, ContentType: "image/jpeg", SourceType: trip.CoverSourceSelf,
	}); err != fault.Forbidden {
		t.Fatalf("member before publication: %v", err)
	}
}

func TestRemovePropagatesMissingTripAndPinChecksAccess(t *testing.T) {
	missing := &fakeRepo{getErr: fault.NotFound}
	if _, err := trip.New(missing).Remove(context.Background(), "user", "trip-a"); err != fault.NotFound {
		t.Fatalf("missing remove: %v", err)
	}
	if err := trip.New(missing).Pin(context.Background(), "user", "trip-a"); err != fault.NotFound {
		t.Fatalf("missing pin: %v", err)
	}

	accessible := &fakeRepo{current: trip.Trip{ID: "trip-a", OwnerID: "owner"}}
	if err := trip.New(accessible).Pin(context.Background(), "member", "trip-a"); err != nil || !accessible.pinned {
		t.Fatalf("member pin: %v pinned=%v", err, accessible.pinned)
	}
}
