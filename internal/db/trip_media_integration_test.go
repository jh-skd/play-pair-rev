//go:build integration

package db

import (
	"bytes"
	"io"
	"log/slog"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/tripimages"
	"github.com/Jason-skd/play-pair-rev/internal/tripplaces"
)

func TestTripPlaceAndImagePersistenceIntegration(t *testing.T) {
	ctx, databaseURL, conn := testDatabase(t)
	if err := Migrate(ctx, databaseURL, "up", slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	store, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := conn.Exec(ctx, `INSERT INTO users (id, email, password_hash) VALUES ('u1', 'u1@example.test', '\x00')`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO trips (id, owner_id, idea) VALUES ('t1', 'u1', 'test')`); err != nil {
		t.Fatal(err)
	}

	longitude, latitude := 113.2498, 22.8384
	place, err := store.UpsertTripPlace(ctx, tripplaces.Place{
		TripID: "t1", SubjectKey: "k1", Label: "清晖园", Kind: "place", Fingerprint: "fp1",
		City: "佛山", CountryCode: "CN", PlaceID: "osm:W:1", Name: "清晖园",
		Address: "佛山市 · 广东省 · 中国", Longitude: &longitude, Latitude: &latitude,
		Source: "photon", Precision: "exact",
	})
	if err != nil {
		t.Fatal(err)
	}
	if place.Name != "清晖园" || place.Longitude == nil || *place.Longitude != longitude {
		t.Fatalf("place = %+v", place)
	}
	places, err := store.ListTripPlaces(ctx, "t1")
	if err != nil || len(places) != 1 || places[0].SubjectKey != "k1" {
		t.Fatalf("places = %+v, %v", places, err)
	}

	image, err := store.UpsertTripImage(ctx, tripimages.Image{
		TripID: "t1", SubjectKey: "cover", PublicID: "pub1", Kind: "destination", Fingerprint: "fp1",
		Provider: "pixabay", Image: []byte("jpeg"), ContentType: "image/jpeg",
		UpstreamURL: "https://cdn.pixabay.com/a.jpg", SourcePageURL: "https://pixabay.com/photos/a",
		Author: "A", License: "Pixabay Content License", QueryText: "郴州",
	})
	if err != nil {
		t.Fatal(err)
	}
	if image.PublicID != "pub1" || !bytes.Equal(image.Image, []byte("jpeg")) {
		t.Fatalf("image = %+v", image)
	}
	byID, err := store.GetTripImageByPublicID(ctx, "pub1")
	if err != nil || byID.SubjectKey != "cover" {
		t.Fatalf("byID = %+v, %v", byID, err)
	}
	if err := store.SetTripImageContent(ctx, "pub1", []byte("png"), "image/png"); err != nil {
		t.Fatal(err)
	}
	updated, err := store.GetTripImage(ctx, "t1", "cover")
	if err != nil || !bytes.Equal(updated.Image, []byte("png")) || updated.ContentType != "image/png" {
		t.Fatalf("updated = %+v, %v", updated, err)
	}
	if err := store.DeleteTripImage(ctx, "t1", "cover"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetTripImage(ctx, "t1", "cover"); err == nil {
		t.Fatal("deleted binding must not be readable")
	}

	// The home summary reads the persisted cover without an image lookup.
	if _, err := store.UpsertTripImage(ctx, tripimages.Image{
		TripID: "t1", SubjectKey: "cover", PublicID: "pub2", Kind: "destination", Fingerprint: "fp2",
		Provider: "pixabay", SourcePageURL: "https://pixabay.com/photos/b", Author: "B",
	}); err != nil {
		t.Fatal(err)
	}
	summaries, err := store.ListTrips(ctx, "u1", 10, 0)
	if err != nil || len(summaries) != 1 || summaries[0].AutoCoverPublicID != "pub2" {
		t.Fatalf("summaries = %+v, %v", summaries, err)
	}
}
