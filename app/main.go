package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

// e2eHook is set only by test builds (-tags e2e); the shipping binary has no auto-unlock path.
var e2eHook func(*Engine)

func main() {
	dir := os.Getenv("SHELLKEEP_DATA_DIR")
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			log.Fatal(err)
		}
		dir = filepath.Join(base, "Shellkeep")
	}
	eng := NewEngine(dir)
	if e2eHook != nil {
		e2eHook(eng)
	}
	st := eng.St
	fw := &ForwardService{St: st}
	if err := fw.init(); err != nil {
		log.Fatal(err)
	}
	app := application.New(application.Options{
		Name:        "Shellkeep",
		Description: "SSH/SFTP client",
		Services: []application.Service{
			application.NewService(&VaultService{E: eng}),
			application.NewService(&HostService{St: st}),
			application.NewService(&LocalService{}),
			application.NewService(&AzureService{St: st}),
			application.NewService(&SnippetService{St: st}),
			application.NewService(fw),
			application.NewService(&GroupService{St: st}),
			application.NewService(&HistoryService{St: st}),
			application.NewService(NewUpdateService()),
		},
		Assets:     application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		Mac:        application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		OnShutdown: func() { eng.Lock() },
	})
	app.HandleStream("term", termHandler(st))
	app.HandleStream("sftp", sftpHandler(st))
	app.HandleStream("kube", kubeHandler(st))
	app.HandleStream("kubeexec", kubeExecHandler(st))
	app.HandleStream("kubeazureexec", kubeAzureExecHandler(st))
	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Shellkeep", Width: 1360, Height: 860, MinWidth: 960, MinHeight: 600,
		BackgroundColour: application.NewRGB(18, 20, 28), URL: "/", EnableFileDrop: true,
	})
	win.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		target := ""
		if d := e.Context().DropTargetDetails(); d != nil {
			target = d.ElementID
		}
		app.Event.Emit("files-dropped", map[string]any{"files": e.Context().DroppedFiles(), "target": target})
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
