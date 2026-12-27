package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"tuneport/internal/storage"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	dir, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	dir = filepath.Join(dir, "TunePort", "desktop")
	if err = os.MkdirAll(dir, 0700); err != nil {
		log.Fatal(err)
	}
	path := filepath.Join(dir, "cache.sqlite")
	db, err := storage.Open(path)
	if err != nil {
		showDatabaseError(path, err)
		log.Fatal(err)
	}
	defer db.Close()
	app := &App{dir: dir, db: db}
	web, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}
	opts := &options.App{
		Title: "TunePort", Width: 1280, Height: 800, MinWidth: 640, MinHeight: 520, Frameless: true,
		BackgroundColour:   options.NewRGB(18, 17, 22),
		SingleInstanceLock: &options.SingleInstanceLock{UniqueId: "77c39a71-7167-4b84-91b6-fc9bce1d5f58"},
		AssetServer:        &assetserver.Options{Assets: web, Handler: newCoverServer(db)},
		OnStartup:          func(ctx context.Context) { app.ctx = ctx },
		OnShutdown: func(context.Context) {
			app.Cancel()
			app.work.Lock()
			app.work.Unlock()
		},
		Bind:    []interface{}{app},
		Windows: &windows.Options{WindowClassName: "TunePortMainWindow"},
	}
	configureWindows(opts, filepath.Join(dir, "window.json"))
	err = wails.Run(opts)
	if err != nil {
		log.Fatal(err)
	}
}
