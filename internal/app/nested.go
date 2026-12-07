package app

import (
	"errors"
	"fmt"
	"time"

	"github.com/tonbiattack/zip-scope/internal/archive"
	"github.com/tonbiattack/zip-scope/internal/store"
)

// maxNestedDepth caps how many archives deep the viewer descends. Two levels
// (outer.zip › chapter.zip › page.zip) covers comic and document bundles while
// keeping the memory cost bounded.
const maxNestedDepth = 2

// ErrNotNestedEntry is returned when EnterNested is asked for an image entry.
var ErrNotNestedEntry = errors.New("app: not a nested archive")

// ErrNestedReadOnly is returned when an operation that needs a real file path
// is attempted on an archive opened from inside another archive.
var ErrNestedReadOnly = errors.New("app: nested archives cannot be modified")

// lookupFile resolves an archive id that must live on disk, rejecting nested
// archives because they have no path to move, rename or delete.
func (a *App) lookupFile(id int64) (*openArchive, error) {
	oa, err := a.lookup(id)
	if err != nil {
		return nil, err
	}
	if oa.nested {
		return nil, ErrNestedReadOnly
	}
	return oa, nil
}

// EnterNested opens the archive stored at ordinal inside the archive id and
// returns its summary. The inner archive is read into memory and registered
// under a synthetic negative id; it is never added to the SQLite index.
func (a *App) EnterNested(id int64, ordinal int) (ArchiveSummary, error) {
	parent, err := a.lookup(id)
	if err != nil {
		return ArchiveSummary{}, err
	}
	if parent.nested && parent.depth >= maxNestedDepth {
		return ArchiveSummary{}, fmt.Errorf("app: nested archives are supported up to %d levels", maxNestedDepth)
	}

	entry, ok := parent.arc.Entry(parent.arc.IndexOfOrdinal(ordinal))
	if !ok {
		return ArchiveSummary{}, fmt.Errorf("app: entry %d is not indexed", ordinal)
	}
	if entry.Kind != archive.KindArchive {
		return ArchiveSummary{}, ErrNotNestedEntry
	}

	data, err := parent.arc.ReadEntry(ordinal)
	if err != nil {
		return ArchiveSummary{}, err
	}
	display := parent.arc.DisplayPath() + " › " + entry.Name
	inner, err := archive.OpenBytes(data, display, a.limits())
	if err != nil {
		return ArchiveSummary{}, err
	}

	a.mu.Lock()
	a.nextNestedID--
	nestedID := a.nextNestedID
	oa := &openArchive{
		id:      nestedID,
		path:    display,
		name:    entry.Name,
		arc:     inner,
		opened:  time.Now(),
		lastUse: time.Now(),
		nested:  true,
		parent:  id,
		depth:   parent.depth + 1,
	}
	a.archives[nestedID] = oa
	a.mu.Unlock()

	cover := -1
	if inner.Count() > 0 {
		cover = inner.Entries()[0].Ordinal
	}
	status := store.StatusOK
	if inner.Count() == 0 {
		status = store.StatusEmpty
	}
	return ArchiveSummary{
		ID:           nestedID,
		Path:         display,
		Name:         entry.Name,
		Size:         int64(len(data)),
		ModTime:      time.Now().UnixMilli(),
		Count:        inner.Count(),
		Status:       status,
		CoverOrdinal: cover,
		CoverWidth:   snapWidth(a.cfg.Get().ThumbSize),
		Nested:       true,
		ParentID:     id,
	}, nil
}
