//go:build windows

package shellreg

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// RegisterExplorer writes the per-user "Open with" and folder/drive verbs for
// exe. It uses HKCU\Software\Classes, so it needs no administrator rights and
// only affects the current user.
//
// Nothing here changes the default application for .zip or .cbz; "Open with"
// gains ZipScope as a candidate, and the context menu gains explicit verbs.
func RegisterExplorer(exe string) error {
	exe = strings.TrimSpace(exe)
	if exe == "" {
		return fmt.Errorf("shellreg: empty executable path")
	}
	for _, k := range explorerKeys(exe) {
		if err := writeKey(k); err != nil {
			return err
		}
	}
	NotifyShell()
	return nil
}

// UnregisterExplorer removes everything RegisterExplorer added and leaves the
// rest of the .zip/.cbz registration untouched.
func UnregisterExplorer() error {
	for _, v := range explorerDeleteValues() {
		if err := deleteValue(v.path, v.name); err != nil {
			return err
		}
	}
	for _, path := range explorerDeleteKeys() {
		if err := deleteKeyTree(path); err != nil {
			return err
		}
	}
	NotifyShell()
	return nil
}

func writeKey(k regKey) error {
	key, _, err := registry.CreateKey(
		registry.CURRENT_USER,
		k.path,
		registry.QUERY_VALUE|registry.SET_VALUE|registry.CREATE_SUB_KEY,
	)
	if err != nil {
		return fmt.Errorf("shellreg: open %s: %w", k.path, err)
	}
	defer key.Close()

	for _, v := range k.values {
		if err := key.SetStringValue(v.name, v.data); err != nil {
			return fmt.Errorf("shellreg: set %s\\%s: %w", k.path, v.name, err)
		}
	}
	return nil
}

func deleteValue(path, name string) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("shellreg: open %s: %w", path, err)
	}
	defer key.Close()

	if err := key.DeleteValue(name); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("shellreg: delete %s\\%s: %w", path, name, err)
	}
	return nil
}

// deleteKeyTree removes path and its subkeys. registry.DeleteKey only deletes
// a key after its children are gone.
func deleteKeyTree(path string) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.READ)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("shellreg: open %s: %w", path, err)
	}
	names, err := key.ReadSubKeyNames(-1)
	key.Close()
	if err != nil {
		return fmt.Errorf("shellreg: list %s: %w", path, err)
	}
	for _, name := range names {
		if err := deleteKeyTree(path + `\` + name); err != nil {
			return err
		}
	}
	if err := registry.DeleteKey(registry.CURRENT_USER, path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("shellreg: delete %s: %w", path, err)
	}
	return nil
}
