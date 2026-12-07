package shellreg

import (
	"strings"
	"testing"
)

const testExe = `C:\Users\tester\AppData\Local\Programs\ZipScope\ZipScope.exe`

func findKey(keys []regKey, path string) *regKey {
	for i := range keys {
		if keys[i].path == path {
			return &keys[i]
		}
	}
	return nil
}

func valueOf(k *regKey, name string) (string, bool) {
	for _, v := range k.values {
		if v.name == name {
			return v.data, true
		}
	}
	return "", false
}

func TestExplorerKeysRegisterOpenWithAndVerbs(t *testing.T) {
	keys := explorerKeys(testExe)

	app := findKey(keys, `Software\Classes\Applications\ZipScope.exe`)
	if app == nil {
		t.Fatal("Applications\\ZipScope.exe is not registered")
	}
	if v, _ := valueOf(app, "FriendlyAppName"); v != "ZipScope" {
		t.Fatalf("FriendlyAppName = %q", v)
	}

	openCmd := findKey(keys, `Software\Classes\Applications\ZipScope.exe\shell\open\command`)
	if openCmd == nil {
		t.Fatal("open command is not registered")
	}
	if v, _ := valueOf(openCmd, ""); v != `"`+testExe+`" "%1"` {
		t.Fatalf("open command = %q", v)
	}

	supported := findKey(keys, `Software\Classes\Applications\ZipScope.exe\SupportedTypes`)
	if supported == nil {
		t.Fatal("SupportedTypes is not registered")
	}
	for _, ext := range []string{".zip", ".cbz"} {
		if _, ok := valueOf(supported, ext); !ok {
			t.Errorf("SupportedTypes is missing %s", ext)
		}
	}

	for _, ext := range []string{".zip", ".cbz"} {
		progids := findKey(keys, `Software\Classes\`+ext+`\OpenWithProgids`)
		if progids == nil {
			t.Fatalf("%s\\OpenWithProgids is not registered", ext)
		}
		if _, ok := valueOf(progids, ProgramID); !ok {
			t.Errorf("%s\\OpenWithProgids is missing %s", ext, ProgramID)
		}
	}

	folder := findKey(keys, `Software\Classes\Directory\shell\ZipScope`)
	if folder == nil {
		t.Fatal("folder verb is not registered")
	}
	if v, _ := valueOf(folder, ""); v != "ZipScopeで開く" {
		t.Fatalf("folder verb label = %q", v)
	}
	folderCmd := findKey(keys, `Software\Classes\Directory\shell\ZipScope\command`)
	if v, _ := valueOf(folderCmd, ""); v != `"`+testExe+`" "%1"` {
		t.Fatalf("folder command = %q", v)
	}

	bgCmd := findKey(keys, `Software\Classes\Directory\Background\shell\ZipScope\command`)
	if v, _ := valueOf(bgCmd, ""); v != `"`+testExe+`" "%V"` {
		t.Fatalf("background command = %q", v)
	}

	driveCmd := findKey(keys, `Software\Classes\Drive\shell\ZipScope\command`)
	if v, _ := valueOf(driveCmd, ""); v != `"`+testExe+`" "%1"` {
		t.Fatalf("drive command = %q", v)
	}
}

func TestExplorerKeysNeverBecomeDefaultHandler(t *testing.T) {
	for _, k := range explorerKeys(testExe) {
		if k.path == `Software\Classes\.zip` || k.path == `Software\Classes\.cbz` {
			t.Errorf("plan writes the default value of %s", k.path)
		}
		if _, ok := valueOf(&k, ""); ok && k.path == `Software\Classes\.zip\OpenWithProgids` {
			t.Errorf("unexpected default value under %s", k.path)
		}
	}
}

func TestUnregisterKeepsSharedKeys(t *testing.T) {
	for _, path := range explorerDeleteKeys() {
		clean := strings.ToLower(path)
		if clean == `software\classes\.zip` || clean == `software\classes\.cbz` {
			t.Errorf("unregister would delete the shared key %s", path)
		}
	}
	for _, v := range explorerDeleteValues() {
		clean := strings.ToLower(v.path)
		if clean != `software\registeredapplications` &&
			clean != `software\classes\.zip\openwithprogids` &&
			clean != `software\classes\.cbz\openwithprogids` {
			t.Errorf("unexpected shared-key removal %s", v.path)
		}
	}
}
