// SubPas corrects the timing of a subtitle, so that it fits a video.
package main

import (
	"embed"
	"io/fs"
	"log"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend
var frontend embed.FS

func main() {
	if len(os.Args) > 1 && os.Args[1] == "match" {
		os.Exit(matchCommand(os.Args[2:]))
	}

	assets, err := fs.Sub(frontend, "frontend")
	if err != nil {
		log.Fatal(err)
	}
	app := &App{}
	err = wails.Run(&options.App{
		Title:            "SubPas",
		Width:            760,
		Height:           720, // fits a 768 pixel screen with a taskbar
		MinWidth:         520,
		MinHeight:        560,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 15, G: 27, B: 32, A: 255},
		OnStartup:        app.startup,
		OnDomReady:       raise,
		OnShutdown:       app.shutdown,
		ErrorFormatter:   formatError,
		Bind:             []any{app},
		DragAndDrop:      &options.DragAndDrop{EnableFileDrop: true, DisableWebViewDrop: true},
		Windows:          &windows.Options{Theme: windows.SystemDefault},
	})
	if err != nil {
		log.Fatal(err)
	}
}
