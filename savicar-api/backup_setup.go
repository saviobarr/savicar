package main

import (
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	appbackup "savicar-api/internal/application/backup"
	domainbackup "savicar-api/internal/domain/backup"
	"savicar-api/internal/infrastructure/persistence"
	"savicar-api/internal/infrastructure/remotebackup"
	"savicar-api/internal/infrastructure/storage"
)

// newBackupService wires the backup module. Configuration (all optional, .env):
//
//	BACKUP_ENABLED  true|false   automatic daily backup (default true)
//	BACKUP_HOUR     0-23         local hour after which the daily run happens (default 2)
//	BACKUP_KEEP     N            archives kept (default 14)
//	BACKUP_DIR      path         destination folder (default: "backups" next to the executable)
//
// Off-machine copy (all four required, otherwise local backups only):
//
//	BACKUP_UPLOAD_URL, BACKUP_TENANT_ID, BACKUP_UPLOAD_TOKEN, BACKUP_KEY   (see tools/backupctl)
func newBackupService(conn *sql.DB) *appbackup.Service {
	dir := os.Getenv("BACKUP_DIR")
	if dir == "" {
		base := "."
		if exe, err := os.Executable(); err == nil {
			base = filepath.Dir(exe)
		}
		dir = filepath.Join(base, "backups")
	}
	store, err := storage.NewLocalBackupStore(dir)
	if err != nil {
		slog.Error("backup: pasta de destino indisponível", "dir", dir, "error", err)
		return nil
	}

	enabled := true
	switch strings.ToLower(os.Getenv("BACKUP_ENABLED")) {
	case "false", "0", "no", "off":
		enabled = false
	}
	hour, err := strconv.Atoi(os.Getenv("BACKUP_HOUR"))
	if err != nil {
		hour = 2
	}
	keep, err := strconv.Atoi(os.Getenv("BACKUP_KEEP"))
	if err != nil {
		keep = 14
	}

	var remote domainbackup.Remote
	if r := remotebackup.NewFromEnv(); r != nil {
		remote = r
	}

	return appbackup.NewService(
		persistence.NewMySQLBackupDumper(conn),
		store,
		domainbackup.Settings{Enabled: enabled, Hour: hour, Keep: keep, Dir: dir},
		remote,
	)
}
