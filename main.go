// Command zipscope is the Windows desktop viewer.
package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"github.com/tonbiattack/zip-scope/internal/app"
	"github.com/tonbiattack/zip-scope/internal/shellreg"
	"github.com/tonbiattack/zip-scope/internal/singleinstance"
)

//go:embed all:frontend/dist
var assets embed.FS

// instancePipe is the per-session named pipe that makes later launches hand
// their target to the running window instead of opening a second one.
const instancePipe = "zipscope-single-instance"

func main() {
	if handled, err := runUtility(os.Args[1:]); handled {
		if err != nil {
			log.Printf("zipscope: %v", err)
			os.Exit(1)
		}
		return
	}

	// A path on the command line comes from the Explorer context menu, a folder
	// drop, or "Open with". It selects that location instead of restoring the
	// last one.
	target := startupArg(os.Args[1:])

	// Only the first process shows a window. Every later launch forwards its
	// path over the pipe and exits, so "ZipScopeで開く" adds a tab.
	srv, primary, instErr := singleinstance.Acquire(instancePipe, target)
	if instErr != nil {
		// A broken pipe must not stop the viewer from starting. Run as a
		// normal window in that case; a duplicate window is better than none.
		log.Printf("zipscope: single instance unavailable: %v", instErr)
	}
	if instErr == nil && !primary {
		return
	}

	dir, err := dataDir()
	if err != nil {
		log.Fatalf("zipscope: %v", err)
	}

	application, err := app.New(dir)
	if err != nil {
		log.Fatalf("zipscope: %v", err)
	}

	application.SetStartupTarget(target)
	if srv != nil {
		srv.Serve(application.ExternalOpen)
	}

	cfg := application.GetSettings()

	err = wails.Run(&options.App{
		Title:     "ZipScope",
		Width:     cfg.WindowWidth,
		Height:    cfg.WindowHeight,
		MinWidth:  900,
		MinHeight: 600,
		AssetServer: &assetserver.Options{
			Assets: assets,
			// Everything that is not a bundled asset falls through to the image
			// handler, which only understands /img/<validated id>.
			Handler: application.ImageHandler(),
		},
		BackgroundColour: &options.RGBA{R: 18, G: 18, B: 20, A: 255},
		OnStartup:        application.Startup,
		OnShutdown:       application.Shutdown,
		Bind:             []interface{}{application},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			DisableWindowIcon:    false,
		},
	})
	if err != nil {
		log.Printf("zipscope: %v", err)
		os.Exit(1)
	}
}

// runUtility handles the command-line switches that maintain the Explorer
// registration. They must not start the GUI: install.cmd calls them after it
// copies the files.
func runUtility(args []string) (bool, error) {
	for _, a := range args {
		switch a {
		case "--register-explorer":
			exe, err := os.Executable()
			if err != nil {
				return true, err
			}
			return true, shellreg.RegisterExplorer(exe)
		case "--unregister-explorer":
			return true, shellreg.UnregisterExplorer()
		}
	}
	return false, nil
}

// startupArg returns the first argument that names an existing folder or
// ZIP/CBZ file. Flags and anything else are ignored so an unexpected argument
// cannot make the app try to open an arbitrary path.
func startupArg(args []string) string {
	for _, a := range args {
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		abs, err := filepath.Abs(a)
		if err != nil {
			continue
		}
		fi, err := os.Stat(abs)
		if err != nil {
			continue
		}
		if fi.IsDir() {
			return abs
		}
		switch strings.ToLower(filepath.Ext(abs)) {
		case ".zip", ".cbz":
			return abs
		}
	}
	return ""
}

// dataDir resolves %LOCALAPPDATA%/ZipScope.
func dataDir() (string, error) {
	return app.DataDir()
}
