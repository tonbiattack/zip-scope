package shellreg

import "fmt"

// regValue is one value inside a key. An empty name is the key's default value.
type regValue struct {
	name string
	data string
}

// regKey is a key with values to create or overwrite. Registration only adds
// ZipScope's own keys and values; it never changes the default handler for
// .zip or .cbz, so Windows keeps opening archives with the user's chosen app.
type regKey struct {
	path   string
	values []regValue
}

// ProgramID is the ProgID used for ZipScope's "Open with" entry.
const ProgramID = "ZipScope.Archive"

// ApplicationName is the executable name used under Applications\.
const ApplicationName = "ZipScope.exe"

// explorerKeys is the complete per-user registration for "Open with" and the
// folder/background/drive verbs. It is exported to tests through unexported
// helpers; nothing outside this package needs the plan.
func explorerKeys(exe string) []regKey {
	quoted := `"` + exe + `"`
	open := quoted + ` "%1"`
	openFolder := quoted + ` "%V"`

	classes := `Software\Classes\`
	app := classes + `Applications\` + ApplicationName

	keys := []regKey{
		// "Open with" candidate for ZipScope.exe. SupportedTypes is what makes
		// Explorer list ZipScope for .zip/.cbz without claiming the default.
		{
			path: app,
			values: []regValue{
				{name: "FriendlyAppName", data: "ZipScope"},
				{name: "DefaultIcon", data: quoted + ",0"},
			},
		},
		{
			path:   app + `\shell\open\command`,
			values: []regValue{{data: open}},
		},
		{
			path: app + `\SupportedTypes`,
			values: []regValue{
				{name: extZip, data: ""},
				{name: extCbz, data: ""},
			},
		},

		// A ProgID gives the OpenWithProgids entries a friendly name and icon.
		{
			path: classes + ProgramID,
			values: []regValue{
				{data: "ZIP/CBZ アーカイブ"},
				{name: "DefaultIcon", data: quoted + ",0"},
			},
		},
		{
			path:   classes + ProgramID + `\shell\open\command`,
			values: []regValue{{data: open}},
		},
		{
			path:   classes + extZip + `\OpenWithProgids`,
			values: []regValue{{name: ProgramID, data: ""}},
		},
		{
			path:   classes + extCbz + `\OpenWithProgids`,
			values: []regValue{{name: ProgramID, data: ""}},
		},

		// Folder, folder-background and drive verbs. These show in the classic
		// menu (Windows 10, and "Show more options" on Windows 11).
		{
			path: classes + `Directory\shell\ZipScope`,
			values: []regValue{
				{data: "ZipScopeで開く"},
				{name: "Icon", data: quoted + ",0"},
				{name: "MultiSelectModel", data: "Single"},
			},
		},
		{
			path:   classes + `Directory\shell\ZipScope\command`,
			values: []regValue{{data: open}},
		},
		{
			path: classes + `Directory\Background\shell\ZipScope`,
			values: []regValue{
				{data: "ZipScopeで開く"},
				{name: "Icon", data: quoted + ",0"},
			},
		},
		{
			path:   classes + `Directory\Background\shell\ZipScope\command`,
			values: []regValue{{data: openFolder}},
		},
		{
			path: classes + `Drive\shell\ZipScope`,
			values: []regValue{
				{data: "ZipScopeで開く"},
				{name: "Icon", data: quoted + ",0"},
				{name: "MultiSelectModel", data: "Single"},
			},
		},
		{
			path:   classes + `Drive\shell\ZipScope\command`,
			values: []regValue{{data: open}},
		},

		// Default Programs entry. This is advisory only; the user still picks
		// the default app in Windows Settings.
		{
			path: `Software\ZipScope\Capabilities`,
			values: []regValue{
				{data: "ZipScope"},
				{name: "ApplicationName", data: "ZipScope"},
				{name: "ApplicationDescription", data: "ZIP/CBZ ビューアー"},
			},
		},
		{
			path: `Software\ZipScope\Capabilities\FileAssociations`,
			values: []regValue{
				{name: extZip, data: ProgramID},
				{name: extCbz, data: ProgramID},
			},
		},
		{
			path:   `Software\RegisteredApplications`,
			values: []regValue{{name: "ZipScope", data: `Software\ZipScope\Capabilities`}},
		},
	}
	return keys
}

// explorerDeleteKeys are trees owned entirely by ZipScope. Nothing here is a
// key Windows or another application relies on.
func explorerDeleteKeys() []string {
	return []string{
		`Software\Classes\Applications\` + ApplicationName,
		`Software\Classes\` + ProgramID,
		`Software\Classes\Directory\shell\ZipScope`,
		`Software\Classes\Directory\Background\shell\ZipScope`,
		`Software\Classes\Drive\shell\ZipScope`,
		`Software\ZipScope\Capabilities`,
	}
}

// explorerDeleteValues are values inside keys that other applications also use.
// Only ZipScope's own value is removed; the keys stay.
func explorerDeleteValues() []regRemoval {
	return []regRemoval{
		{path: `Software\RegisteredApplications`, name: "ZipScope"},
		{path: `Software\Classes\.zip\OpenWithProgids`, name: ProgramID},
		{path: `Software\Classes\.cbz\OpenWithProgids`, name: ProgramID},
	}
}

// regRemoval names one value to delete from a key ZipScope does not own.
type regRemoval struct {
	path string
	name string
}

// commandFor returns the command line used by the verbs, for tests.
func commandFor(exe string) string { return fmt.Sprintf(`"%s" "%%1"`, exe) }
