package backup

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"sort"
	"sync"
	"time"

	domain "savicar-api/internal/domain/backup"
)

const (
	namePrefix = "savicar-backup-"
	nameSuffix = ".zip"

	preRestorePrefix = "pre-restore-"
)

var nameRe = regexp.MustCompile(`^(savicar-backup|pre-restore)-\d{8}-\d{6}\.zip$`)

// ValidName reports whether name is a file this module could have created.
// It is the guard against path traversal in download/restore/delete.
func ValidName(name string) bool { return nameRe.MatchString(name) }

type Service struct {
	dumper   domain.Dumper
	store    domain.Store
	settings domain.Settings
	remote   domain.Remote
	mu       sync.Mutex
	lastFail time.Time

	syncMu       sync.Mutex
	lastSyncFail time.Time
}

// NewService wires the module. remote may be nil (local backups only).
func NewService(d domain.Dumper, s domain.Store, settings domain.Settings, remote domain.Remote) *Service {
	if settings.Keep < 1 {
		settings.Keep = 14
	}
	if settings.Hour < 0 || settings.Hour > 23 {
		settings.Hour = 2
	}
	if remote != nil && !remote.Enabled() {
		remote = nil
	}
	settings.Remote = remote != nil
	return &Service{dumper: d, store: s, settings: settings, remote: remote}
}

func (s *Service) Settings() domain.Settings { return s.settings }

func (s *Service) lock() error {
	if !s.mu.TryLock() {
		return domain.ErrBusy
	}
	return nil
}

// Run creates a new backup archive and applies the retention policy.
func (s *Service) Run(ctx context.Context) (domain.Info, error) {
	if err := s.lock(); err != nil {
		return domain.Info{}, err
	}
	defer s.mu.Unlock()
	info, err := s.runLocked(ctx, namePrefix)
	if err == nil && s.remote != nil {
		// Off-machine copy in the background: the request returns as soon as the local file exists.
		go func() { _ = s.SyncRemote(context.Background(), false) }()
	}
	return info, err
}

func isRegular(name string) bool {
	return len(name) >= len(namePrefix) && name[:len(namePrefix)] == namePrefix
}

// SyncRemote uploads the newest regular backup when it has no remote copy yet.
// With force=false a recent failure is respected (30 min back-off), so a machine
// without internet does not retry on every tick.
func (s *Service) SyncRemote(ctx context.Context, force bool) error {
	if s.remote == nil {
		return nil
	}
	if !s.syncMu.TryLock() {
		return domain.ErrBusy
	}
	defer s.syncMu.Unlock()
	if !force && !s.lastSyncFail.IsZero() && time.Since(s.lastSyncFail) < 30*time.Minute {
		return nil
	}

	var target domain.Info
	for _, i := range s.list() {
		if isRegular(i.Name) {
			target = i
			break
		}
	}
	if target.Name == "" || target.Uploaded {
		return nil
	}

	fail := func(err error) error {
		s.lastSyncFail = time.Now()
		s.store.AppendLog(domain.LogEntry{At: time.Now(), Kind: "upload", File: target.Name, Message: err.Error()})
		slog.Error("envio do backup ao Drive falhou", "file", target.Name, "error", err)
		return err
	}
	f, _, err := s.store.Open(target.Name)
	if err != nil {
		return fail(err)
	}
	defer f.Close()
	if err := s.remote.Upload(ctx, target.Name, f); err != nil {
		return fail(err)
	}
	s.lastSyncFail = time.Time{}
	s.store.MarkUploaded(target.Name)
	s.store.AppendLog(domain.LogEntry{At: time.Now(), Kind: "upload", Success: true, File: target.Name})
	return nil
}

func (s *Service) runLocked(ctx context.Context, prefix string) (domain.Info, error) {
	name := prefix + time.Now().Format("20060102-150405") + nameSuffix
	info, err := s.write(ctx, name)
	if err != nil {
		s.store.AppendLog(domain.LogEntry{At: time.Now(), Kind: "backup", File: name, Message: err.Error()})
		slog.Error("backup falhou", "file", name, "error", err)
		return domain.Info{}, err
	}
	s.store.AppendLog(domain.LogEntry{At: time.Now(), Kind: "backup", Success: true, File: name,
		Message: fmt.Sprintf("%d bytes", info.SizeBytes)})
	s.prune()
	return info, nil
}

func (s *Service) write(ctx context.Context, name string) (domain.Info, error) {
	w, err := s.store.Create(name)
	if err != nil {
		return domain.Info{}, err
	}
	if err := s.dumper.Dump(ctx, w); err != nil {
		w.Abort()
		return domain.Info{}, err
	}
	if err := w.Commit(); err != nil {
		return domain.Info{}, err
	}
	for _, i := range s.list() {
		if i.Name == name {
			return i, nil
		}
	}
	return domain.Info{Name: name}, nil
}

func (s *Service) list() []domain.Info {
	items, err := s.store.List()
	if err != nil {
		return nil
	}
	sort.Slice(items, func(a, b int) bool { return items[a].CreatedAt.After(items[b].CreatedAt) })
	return items
}

// prune keeps the newest Keep scheduled/manual backups. Safety copies taken
// before a restore are kept separately (last 3).
func (s *Service) prune() {
	var regular, safety []domain.Info
	for _, i := range s.list() {
		if len(i.Name) >= 11 && i.Name[:11] == "pre-restore" {
			safety = append(safety, i)
		} else {
			regular = append(regular, i)
		}
	}
	for _, i := range regular[min(s.settings.Keep, len(regular)):] {
		_ = s.store.Delete(i.Name)
	}
	for _, i := range safety[min(3, len(safety)):] {
		_ = s.store.Delete(i.Name)
	}
}

func (s *Service) List() []domain.Info { return s.list() }

func (s *Service) History(limit int) []domain.LogEntry { return s.store.RecentLog(limit) }

func (s *Service) Open(name string) (domain.ReadSeekCloser, int64, error) {
	if !ValidName(name) {
		return nil, 0, domain.ErrInvalidName
	}
	return s.store.Open(name)
}

func (s *Service) Delete(name string) error {
	if !ValidName(name) {
		return domain.ErrInvalidName
	}
	return s.store.Delete(name)
}

// RestoreFile restores a stored archive.
func (s *Service) RestoreFile(ctx context.Context, name string) error {
	if !ValidName(name) {
		return domain.ErrInvalidName
	}
	f, size, err := s.store.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	return s.restore(ctx, f, size, name)
}

// RestoreUpload restores an archive supplied by the caller (e.g. a new machine).
func (s *Service) RestoreUpload(ctx context.Context, r io.Reader) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	return s.restore(ctx, bytes.NewReader(data), int64(len(data)), "upload")
}

func (s *Service) restore(ctx context.Context, r io.ReaderAt, size int64, label string) error {
	if err := s.lock(); err != nil {
		return err
	}
	defer s.mu.Unlock()

	if err := s.dumper.Validate(r, size); err != nil {
		return err
	}

	// Safety net: snapshot the current state first so a bad restore can be undone.
	if _, err := s.runLocked(ctx, preRestorePrefix); err != nil {
		return fmt.Errorf("não foi possível criar a cópia de segurança antes de restaurar: %w", err)
	}
	if err := s.dumper.Restore(ctx, r, size); err != nil {
		s.store.AppendLog(domain.LogEntry{At: time.Now(), Kind: "restore", File: label, Message: err.Error()})
		slog.Error("restauração falhou", "file", label, "error", err)
		return err
	}
	s.store.AppendLog(domain.LogEntry{At: time.Now(), Kind: "restore", Success: true, File: label})
	return nil
}

// Scheduler runs the daily routine until ctx is cancelled. A missed run (PC
// was off at the scheduled hour) happens as soon as the app is open again.
func (s *Service) Scheduler(ctx context.Context) {
	if !s.settings.Enabled {
		slog.Info("backup automático desativado")
		return
	}
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	s.tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.tick(ctx)
		}
	}
}

func (s *Service) tick(ctx context.Context) {
	// Retry a pending upload (e.g. the machine was offline last night).
	_ = s.SyncRemote(ctx, false)

	now := time.Now()
	if now.Hour() < s.settings.Hour {
		return
	}
	if !s.lastFail.IsZero() && now.Sub(s.lastFail) < 10*time.Minute {
		return // avoid hammering a broken DB
	}
	for _, i := range s.list() {
		if len(i.Name) >= len(namePrefix) && i.Name[:len(namePrefix)] == namePrefix {
			y1, m1, d1 := i.CreatedAt.Date()
			y2, m2, d2 := now.Date()
			if y1 == y2 && m1 == m2 && d1 == d2 {
				return // already backed up today
			}
			break
		}
	}
	if _, err := s.Run(ctx); err != nil && err != domain.ErrBusy {
		s.lastFail = now
	}
}
