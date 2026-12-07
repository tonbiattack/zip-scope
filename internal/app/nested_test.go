package app

import (
	"archive/zip"
	"bytes"
	"errors"
	"path/filepath"
	"testing"
)

// zipBytes builds an in-memory ZIP from the given entries.
func zipBytes(t *testing.T, entries []entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatalf("create entry %q: %v", e.name, err)
		}
		if _, err := w.Write(e.data); err != nil {
			t.Fatalf("write entry %q: %v", e.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

// nestedOrdinal returns the central-directory ordinal of the first entry whose
// kind is "archive".
func nestedOrdinal(t *testing.T, detail ArchiveDetail) int {
	t.Helper()
	for _, e := range detail.Entries {
		if e.Kind == "archive" {
			return e.Ordinal
		}
	}
	t.Fatalf("no archive entry in %+v", detail.Entries)
	return 0
}

func TestEnterNestedArchive(t *testing.T) {
	a := testApp(t)
	dir := t.TempDir()

	inner := zipBytes(t, []entry{
		{"page2.png", encodePNG(t, 12, 10)},
		{"page1.png", encodePNG(t, 12, 10)},
	})
	outer := filepath.Join(dir, "outer.zip")
	makeZip(t, outer, []entry{
		{"chapter1.zip", inner},
		{"cover.jpg", encodeJPEG(t, 20, 20, 90)},
	})

	sum, err := a.IndexArchive(outer)
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	detail, err := a.GetArchiveEntries(sum.ID)
	if err != nil {
		t.Fatalf("entries: %v", err)
	}
	if detail.Nested {
		t.Error("outer archive reported as nested")
	}
	if len(detail.Entries) != 2 {
		t.Fatalf("outer entries = %d, want 2", len(detail.Entries))
	}
	ordinal := nestedOrdinal(t, detail)

	nested, err := a.EnterNested(sum.ID, ordinal)
	if err != nil {
		t.Fatalf("enter nested: %v", err)
	}
	if !nested.Nested || nested.ParentID != sum.ID {
		t.Errorf("nested = %+v", nested)
	}
	if nested.ID >= 0 {
		t.Errorf("nested id = %d, want negative", nested.ID)
	}
	if nested.Name != "chapter1.zip" {
		t.Errorf("name = %q", nested.Name)
	}
	if nested.Count != 2 || nested.Status != "ok" {
		t.Errorf("count/status = %d/%q", nested.Count, nested.Status)
	}

	innerDetail, err := a.GetArchiveEntries(nested.ID)
	if err != nil {
		t.Fatalf("inner entries: %v", err)
	}
	if !innerDetail.Nested {
		t.Error("inner detail not marked nested")
	}
	if len(innerDetail.Entries) != 2 || innerDetail.Entries[0].Name != "page1.png" {
		t.Fatalf("inner entries = %+v", innerDetail.Entries)
	}
	for _, e := range innerDetail.Entries {
		if e.Kind != "image" {
			t.Errorf("entry %q kind = %q", e.Name, e.Kind)
		}
	}

	// Images inside the nested archive must decode through the normal path.
	if _, err := a.FullImage(nested.ID, innerDetail.Entries[0].Ordinal); err != nil {
		t.Fatalf("full image from nested archive: %v", err)
	}

	// A nested archive has no filesystem path, so mutating operations refuse.
	if _, err := a.RenameArchive(nested.ID, "renamed.zip"); !errors.Is(err, ErrNestedReadOnly) {
		t.Errorf("rename error = %v, want ErrNestedReadOnly", err)
	}
	if _, err := a.EnterNested(nested.ID, innerDetail.Entries[0].Ordinal); !errors.Is(err, ErrNotNestedEntry) {
		t.Errorf("entering an image error = %v, want ErrNotNestedEntry", err)
	}
}

func TestEnterNestedDepthLimit(t *testing.T) {
	a := testApp(t)
	dir := t.TempDir()

	level4 := zipBytes(t, []entry{{"deep.png", encodePNG(t, 6, 6)}})
	level3 := zipBytes(t, []entry{{"level4.zip", level4}})
	level2 := zipBytes(t, []entry{{"level3.zip", level3}})
	outer := filepath.Join(dir, "outer.zip")
	makeZip(t, outer, []entry{{"level2.zip", level2}})

	sum, err := a.IndexArchive(outer)
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	detail, _ := a.GetArchiveEntries(sum.ID)
	first, err := a.EnterNested(sum.ID, nestedOrdinal(t, detail))
	if err != nil {
		t.Fatalf("first level: %v", err)
	}
	secondDetail, _ := a.GetArchiveEntries(first.ID)
	second, err := a.EnterNested(first.ID, nestedOrdinal(t, secondDetail))
	if err != nil {
		t.Fatalf("second level: %v", err)
	}
	thirdDetail, _ := a.GetArchiveEntries(second.ID)
	if _, err := a.EnterNested(second.ID, nestedOrdinal(t, thirdDetail)); err == nil {
		t.Fatal("third level was allowed")
	}
}
