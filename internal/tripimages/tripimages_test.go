package tripimages

import (
	"context"
	"errors"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/media"
)

type fakeRepo struct {
	images  map[string]Image
	deletes int
}

func newRepo() *fakeRepo { return &fakeRepo{images: map[string]Image{}} }

func (f *fakeRepo) ListTripImages(context.Context, string) ([]Image, error) {
	result := make([]Image, 0, len(f.images))
	for _, image := range f.images {
		result = append(result, image)
	}
	return result, nil
}

func (f *fakeRepo) GetTripImage(_ context.Context, _, key string) (Image, error) {
	image, ok := f.images[key]
	if !ok {
		return Image{}, fault.NotFound
	}
	return image, nil
}

func (f *fakeRepo) GetTripImageByPublicID(_ context.Context, id string) (Image, error) {
	for _, image := range f.images {
		if image.PublicID == id {
			return image, nil
		}
	}
	return Image{}, fault.NotFound
}

func (f *fakeRepo) UpsertTripImage(_ context.Context, image Image) (Image, error) {
	f.images[image.SubjectKey] = image
	return image, nil
}

func (f *fakeRepo) SetTripImageContent(_ context.Context, id string, data []byte, contentType string) error {
	for key, image := range f.images {
		if image.PublicID == id {
			image.Image, image.ContentType = data, contentType
			f.images[key] = image
		}
	}
	return nil
}

func (f *fakeRepo) DeleteTripImage(_ context.Context, _, key string) error {
	f.deletes++
	delete(f.images, key)
	return nil
}

type fakeMedia struct {
	candidates []media.Candidate
	searches   int
	fetches    int
}

func (f *fakeMedia) Search(context.Context, media.Query) ([]media.Candidate, error) {
	f.searches++
	return f.candidates, nil
}

func (f *fakeMedia) FetchBySource(context.Context, string, string) ([]byte, string, error) {
	f.fetches++
	return []byte("jpeg"), "image/jpeg", nil
}

func TestResolveBindsAndPersistsBytes(t *testing.T) {
	repo, provider := newRepo(), &fakeMedia{candidates: []media.Candidate{{
		Image: media.Image{
			UpstreamURL: "https://cdn.pixabay.com/a.jpg", SourcePageURL: "https://pixabay.com/photos/a",
			Source: "pixabay", Author: "A", License: "Pixabay Content License", Title: "Chenzhou",
		},
	}}}
	service := New(repo, provider)
	image, err := service.Resolve(context.Background(), "user", "trip", Input{
		SubjectKey: "cover", Kind: "destination", Fingerprint: "fp",
		Queries: []Query{{Text: "郴州", LocalQuery: "Chenzhou"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if image.PublicID == "" || string(image.Image) != "jpeg" || image.Provider != "pixabay" {
		t.Fatalf("image = %+v", image)
	}
	if provider.searches != 1 || provider.fetches != 1 {
		t.Fatalf("searches=%d fetches=%d", provider.searches, provider.fetches)
	}
}

func TestResolveReusesBindingWithoutSearch(t *testing.T) {
	repo, provider := newRepo(), &fakeMedia{candidates: []media.Candidate{{
		Image: media.Image{UpstreamURL: "https://cdn.pixabay.com/a.jpg", SourcePageURL: "https://pixabay.com/photos/a", Source: "pixabay"},
	}}}
	service := New(repo, provider)
	input := Input{SubjectKey: "cover", Kind: "destination", Fingerprint: "fp", Queries: []Query{{Text: "郴州"}}}
	first, err := service.Resolve(context.Background(), "user", "trip", input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Resolve(context.Background(), "user", "trip", input)
	if err != nil {
		t.Fatal(err)
	}
	if first.PublicID != second.PublicID || provider.searches != 1 {
		t.Fatalf("first=%+v second=%+v searches=%d", first, second, provider.searches)
	}
}

func TestChangedPlaceDropsStaleBindingWhenNewSubjectHasNoImage(t *testing.T) {
	repo, provider := newRepo(), &fakeMedia{candidates: []media.Candidate{{
		Image: media.Image{UpstreamURL: "https://cdn.pixabay.com/a.jpg", SourcePageURL: "https://pixabay.com/photos/a", Source: "pixabay"},
	}}}
	service := New(repo, provider)
	if _, err := service.Resolve(context.Background(), "user", "trip", Input{
		SubjectKey: "cover", Kind: "destination", Fingerprint: "old", Queries: []Query{{Text: "郴州"}},
	}); err != nil {
		t.Fatal(err)
	}
	provider.candidates = nil
	_, err := service.Resolve(context.Background(), "user", "trip", Input{
		SubjectKey: "cover", Kind: "destination", Fingerprint: "new", Queries: []Query{{Text: "顺德"}},
	})
	if !errors.Is(err, fault.NotFound) {
		t.Fatalf("error = %v", err)
	}
	if repo.deletes != 1 {
		t.Fatalf("stale binding was not removed; deletes=%d", repo.deletes)
	}
}

func TestContentRefetchesSameIdentity(t *testing.T) {
	repo, provider := newRepo(), &fakeMedia{}
	repo.images["cover"] = Image{
		TripID: "trip", SubjectKey: "cover", PublicID: "pub", Provider: "pixabay",
		UpstreamURL: "https://cdn.pixabay.com/a.jpg", SourcePageURL: "https://pixabay.com/photos/a",
	}
	service := New(repo, provider)
	data, contentType, redirect, err := service.Content(context.Background(), "pub")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "jpeg" || contentType != "image/jpeg" || redirect != "" {
		t.Fatalf("data=%q content=%q redirect=%q", data, contentType, redirect)
	}
	if provider.fetches != 1 {
		t.Fatalf("fetches = %d", provider.fetches)
	}
}

func TestContentRedirectsDirectProviderURL(t *testing.T) {
	repo := newRepo()
	repo.images["cover"] = Image{
		TripID: "trip", SubjectKey: "cover", PublicID: "pub", Provider: "wikimedia",
		DirectURL: "https://upload.wikimedia.org/a.jpg", SourcePageURL: "https://commons.wikimedia.org/a",
	}
	service := New(repo, &fakeMedia{})
	_, _, redirect, err := service.Content(context.Background(), "pub")
	if err != nil || redirect == "" {
		t.Fatalf("redirect=%q err=%v", redirect, err)
	}
}
