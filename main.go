package main

import (
	"embed"
	"log"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"nereusdb/internal/driver/mysql"
	"nereusdb/internal/meta"
	"nereusdb/internal/platform"
	"nereusdb/internal/query"
	"nereusdb/internal/safety"
	"nereusdb/internal/service"
	"nereusdb/internal/store"
)

//go:embed all:frontend/dist
var assets embed.FS

// version 由构建脚本通过 -ldflags 注入。
var version = "1.0.0"

func main() {
	// 组合根：驱动注册与依赖装配只发生在这里。
	mysql.Register()

	dataDir, err := platform.DataDir()
	if err != nil {
		log.Fatal(err)
	}
	repo, err := store.OpenSQLite(filepath.Join(dataDir, "nereusdb.db"))
	if err != nil {
		log.Fatal(err)
	}

	secrets := platform.NewKeyringSecrets()
	metaService := meta.New(repo, secrets)
	// 只读连接的临时解锁有效期，过期自动回到只读。
	gate := safety.NewGate(5 * time.Minute)
	executor := query.NewExecutor(repo, metaService, repo, gate)

	// 退出时先关会话，再关本地库。
	shutdown := func() error {
		metaErr := metaService.Close()
		repoErr := repo.Close()
		if metaErr != nil {
			return metaErr
		}
		return repoErr
	}

	app := application.New(application.Options{
		Name:        "NereusDB",
		Description: "Database client",
		Services: []application.Service{
			application.NewService(service.NewAppService(version, secrets.Backend(), shutdown)),
			application.NewService(service.NewConnectionService(repo, secrets, metaService)),
			application.NewService(service.NewMetadataService(metaService)),
			application.NewService(service.NewQueryService(executor)),
			application.NewService(service.NewDataService(executor)),
			application.NewService(service.NewExportService(repo, metaService)),
			application.NewService(service.NewEditService(repo, metaService, gate)),
			application.NewService(service.NewTableService(repo, metaService, gate)),
			application.NewService(service.NewTableDesignService(repo, metaService, gate)),
			application.NewService(service.NewDatabaseService(repo, metaService, gate)),
			application.NewService(service.NewEventService(repo, metaService, gate)),
			application.NewService(service.NewSafetyService(repo, gate)),
			application.NewService(service.NewSettingsService(repo)),
			application.NewService(service.NewHistoryService(repo)),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "NereusDB",
		Width:            1440,
		Height:           900,
		BackgroundColour: application.NewRGB(14, 16, 20),
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
