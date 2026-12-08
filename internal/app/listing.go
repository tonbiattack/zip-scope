package app

import (
	"errors"
	"path/filepath"

	"github.com/tonbiattack/zip-scope/internal/archive"
)

// maxListingEntries caps the read-only file list. Archives with more entries
// report Truncated instead of sending an unbounded JSON payload.
const maxListingEntries = 5000

// ArchiveListing is the full central-directory listing of one archive. Unlike
// the image grid it includes non-image files and directories, so a ZIP of
// documents is still inspectable after ZipScope becomes the default handler.
type ArchiveListing struct {
	ID        int64                  `json:"id"`
	Name      string                 `json:"name"`
	Path      string                 `json:"path"`
	Nested    bool                   `json:"nested"`
	Entries   []archive.ListingEntry `json:"entries"`
	Truncated bool                   `json:"truncated"`
	Images    int                    `json:"images"`
}

// GetArchiveListing returns every entry of an open archive, including entries
// the viewer cannot display. It reads the archive again, so a file modified on
// disk after indexing shows its current contents.
func (a *App) GetArchiveListing(id int64) (*ArchiveListing, error) {
	oa, _, err := a.reindexIfChanged(id)
	if err != nil {
		return nil, classifyImageError(err)
	}
	arc := oa.arc
	entries, truncated, err := arc.Listing(maxListingEntries)
	if err != nil {
		return nil, classifyImageError(err)
	}
	return &ArchiveListing{
		ID:        id,
		Name:      filepath.Base(arc.DisplayPath()),
		Path:      arc.DisplayPath(),
		Nested:    arc.Nested(),
		Entries:   entries,
		Truncated: truncated,
		Images:    arc.Count(),
	}, nil
}

// OpenArchiveInExplorer opens a ZIP in Explorer's built-in compressed-folder
// view. It is the escape hatch for archives that contain no images, and it
// works even when ZipScope is the default handler for .zip.
func (a *App) OpenArchiveInExplorer(id int64) error {
	oa, err := a.lookup(id)
	if err != nil {
		return classifyImageError(err)
	}
	if oa.arc.Nested() {
		return errors.New("app: nested archives have no Explorer view")
	}
	return openZipInExplorer(oa.path)
}
