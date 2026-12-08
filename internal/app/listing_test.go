package app

import (
	"os"
	"path/filepath"
	"testing"
)

// TestGetArchiveListingIncludesNonImages covers the reason the listing exists:
// a ZIP of documents must remain inspectable even though the viewer itself only
// indexes images.
func TestGetArchiveListingIncludesNonImages(t *testing.T) {
	a := testApp(t)
	p := filepath.Join(t.TempDir(), "docs.zip")
	makeZip(t, p, []entry{
		{"readme.txt", []byte("hello")},
		{"report.pdf", []byte("%PDF-1.4")},
		{"cover.jpg", encodeJPEG(t, 40, 40, 20)},
	})

	sum, err := a.IndexArchive(p)
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	l, err := a.GetArchiveListing(sum.ID)
	if err != nil {
		t.Fatalf("listing: %v", err)
	}
	if l.Images != 1 {
		t.Errorf("Images = %d, want 1", l.Images)
	}
	if l.Nested || l.Truncated {
		t.Errorf("Nested=%v Truncated=%v, want false", l.Nested, l.Truncated)
	}
	kinds := map[string]string{}
	for _, e := range l.Entries {
		kinds[e.Name] = e.Kind
	}
	if len(kinds) != 3 {
		t.Fatalf("entries = %d, want 3 (%v)", len(kinds), kinds)
	}
	if kinds["readme.txt"] != "other" || kinds["report.pdf"] != "other" {
		t.Errorf("non-image kinds = %v, want other", kinds)
	}
	if kinds["cover.jpg"] != "image" {
		t.Errorf("cover.jpg kind = %q, want image", kinds["cover.jpg"])
	}
}

// TestGetArchiveListingNested checks that a nested archive lists its own
// entries, and that Explorer integration is refused for it (there is no
// on-disk path to hand to Explorer).
func TestGetArchiveListingNested(t *testing.T) {
	a := testApp(t)
	dir := t.TempDir()

	inner := filepath.Join(dir, "inner.zip")
	makeZip(t, inner, []entry{{"notes.txt", []byte("nested")}})
	innerBytes, err := os.ReadFile(inner)
	if err != nil {
		t.Fatalf("read inner: %v", err)
	}

	outer := filepath.Join(dir, "outer.zip")
	makeZip(t, outer, []entry{
		{"inner.zip", innerBytes},
		{"cover.jpg", encodeJPEG(t, 40, 40, 20)},
	})
	sum, err := a.IndexArchive(outer)
	if err != nil {
		t.Fatalf("index outer: %v", err)
	}
	entries, err := a.GetArchiveEntries(sum.ID)
	if err != nil {
		t.Fatalf("entries: %v", err)
	}
	ordinal := -1
	for _, e := range entries.Entries {
		if e.Kind == "archive" {
			ordinal = e.Ordinal
		}
	}
	if ordinal < 0 {
		t.Fatal("outer archive has no nested entry")
	}
	nested, err := a.EnterNested(sum.ID, ordinal)
	if err != nil {
		t.Fatalf("enter nested: %v", err)
	}

	l, err := a.GetArchiveListing(nested.ID)
	if err != nil {
		t.Fatalf("nested listing: %v", err)
	}
	if !l.Nested {
		t.Error("Nested = false, want true")
	}
	if len(l.Entries) != 1 || l.Entries[0].Name != "notes.txt" {
		t.Errorf("entries = %+v, want notes.txt", l.Entries)
	}
	if err := a.OpenArchiveInExplorer(nested.ID); err == nil {
		t.Error("OpenArchiveInExplorer(nested) = nil, want error")
	}
}
