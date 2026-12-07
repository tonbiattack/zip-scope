package archive

import (
	"archive/zip"
	"bytes"
	"testing"
)

// zipBytes builds an in-memory ZIP from the given entries.
func zipBytes(t *testing.T, entries []zipEntry) []byte {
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

func TestOpenListsNestedArchives(t *testing.T) {
	dir := t.TempDir()
	p := dir + "/outer.zip"
	inner := zipBytes(t, []zipEntry{{"page1.png", makePNG(t, 8, 8)}})
	writeZip(t, p, []zipEntry{
		{"b-page.png", makePNG(t, 8, 8)},
		{"a-chapter.zip", inner},
		{"a-chapter.cbz", inner},
		{"notes.txt", []byte("ignored")},
	})

	a, err := Open(p, DefaultLimits)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if a.Nested() {
		t.Error("file archive reported as nested")
	}
	entries := a.Entries()
	if len(entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(entries))
	}
	wantKinds := []string{KindArchive, KindArchive, KindImage}
	wantNames := []string{"a-chapter.cbz", "a-chapter.zip", "b-page.png"}
	for i, e := range entries {
		if e.Kind != wantKinds[i] {
			t.Errorf("entry %d kind = %q, want %q", i, e.Kind, wantKinds[i])
		}
		if e.Name != wantNames[i] {
			t.Errorf("entry %d name = %q, want %q", i, e.Name, wantNames[i])
		}
	}
	if a.DisplayPath() != p || a.Path() != p {
		t.Errorf("display path = %q, want %q", a.DisplayPath(), p)
	}
}

func TestOpenBytesReadsImages(t *testing.T) {
	inner := zipBytes(t, []zipEntry{
		{"page2.png", makePNG(t, 8, 8)},
		{"page1.png", makePNG(t, 9, 7)},
	})

	a, err := OpenBytes(inner, "outer.zip › chapter.zip", DefaultLimits)
	if err != nil {
		t.Fatalf("open bytes: %v", err)
	}
	if !a.Nested() {
		t.Error("in-memory archive did not report nested")
	}
	if a.DisplayPath() != "outer.zip › chapter.zip" {
		t.Errorf("display path = %q", a.DisplayPath())
	}
	if a.Changed() {
		t.Error("in-memory archive reported as changed")
	}
	if a.Count() != 2 {
		t.Fatalf("count = %d, want 2", a.Count())
	}
	if a.Entries()[0].Name != "page1.png" || a.Entries()[1].Name != "page2.png" {
		t.Errorf("entries not in natural order: %+v", a.Entries())
	}
	data, err := a.ReadEntry(a.Entries()[0].Ordinal)
	if err != nil {
		t.Fatalf("read entry: %v", err)
	}
	if len(data) != len(makePNG(t, 9, 7)) {
		t.Errorf("entry size = %d", len(data))
	}
	if _, err := a.ReadEntry(999); err == nil {
		t.Error("out-of-range ordinal was accepted")
	}
}

func TestOpenBytesRejectsGarbage(t *testing.T) {
	if _, err := OpenBytes([]byte("not a zip"), "bad.zip", DefaultLimits); err == nil {
		t.Fatal("garbage bytes were accepted as a zip")
	}
}

func TestOpenBytesHonoursEntryLimit(t *testing.T) {
	inner := zipBytes(t, []zipEntry{
		{"a.png", makePNG(t, 4, 4)},
		{"b.png", makePNG(t, 4, 4)},
		{"c.png", makePNG(t, 4, 4)},
	})
	a, err := OpenBytes(inner, "inner.zip", Limits{MaxEntries: 2})
	if err != nil {
		t.Fatalf("open bytes: %v", err)
	}
	if a.Count() != 2 {
		t.Errorf("count = %d, want 2", a.Count())
	}
	if a.Skipped() == 0 {
		t.Error("skipped was not reported")
	}
}
