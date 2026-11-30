package storage

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	domain "savicar-api/internal/domain/backup"
)

// LocalBackupStore keeps backup archives and the history log in one folder.
type LocalBackupStore struct {
	dir string
	mu  sync.Mutex // guards the log file
}

func NewLocalBackupStore(dir string) (*LocalBackupStore, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// Leftovers from an interrupted run are never valid archives.
	if parts, _ := filepath.Glob(filepath.Join(dir, "*.part")); len(parts) > 0 {
		for _, p := range parts {
			_ = os.Remove(p)
		}
	}
	return &LocalBackupStore{dir: dir}, nil
}

func (s *LocalBackupStore) Dir() string { return s.dir }

type localBackupWriter struct {
	f     *os.File
	tmp   string
	final string
}

func (w *localBackupWriter) Write(p []byte) (int, error) { return w.f.Write(p) }

func (w *localBackupWriter) Commit() error {
	if err := w.f.Sync(); err != nil {
		w.Abort()
		return err
	}
	if err := w.f.Close(); err != nil {
		_ = os.Remove(w.tmp)
		return err
	}
	return os.Rename(w.tmp, w.final)
}

func (w *localBackupWriter) Abort() {
	_ = w.f.Close()
	_ = os.Remove(w.tmp)
}

func (s *LocalBackupStore) Create(name string) (domain.StoreWriter, error) {
	final := filepath.Join(s.dir, name)
	tmp := final + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return nil, err
	}
	return &localBackupWriter{f: f, tmp: tmp, final: final}, nil
}

func (s *LocalBackupStore) List() ([]domain.Info, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	var out []domain.Info
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".zip") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		_, uerr := os.Stat(filepath.Join(s.dir, e.Name()+".uploaded"))
		out = append(out, domain.Info{Name: e.Name(), SizeBytes: fi.Size(), CreatedAt: fi.ModTime(), Uploaded: uerr == nil})
	}
	return out, nil
}

func (s *LocalBackupStore) Open(name string) (domain.ReadSeekCloser, int64, error) {
	f, err := os.Open(filepath.Join(s.dir, filepath.Base(name)))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, domain.ErrNotFound
		}
		return nil, 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, fi.Size(), nil
}

func (s *LocalBackupStore) MarkUploaded(name string) {
	_ = os.WriteFile(filepath.Join(s.dir, filepath.Base(name)+".uploaded"), []byte(time.Now().Format(time.RFC3339)), 0o644)
}

func (s *LocalBackupStore) Delete(name string) error {
	_ = os.Remove(filepath.Join(s.dir, filepath.Base(name)+".uploaded"))
	err := os.Remove(filepath.Join(s.dir, filepath.Base(name)))
	if errors.Is(err, os.ErrNotExist) {
		return domain.ErrNotFound
	}
	return err
}

func (s *LocalBackupStore) logPath() string { return filepath.Join(s.dir, "backup.log") }

// AppendLog writes one JSON line per event.
func (s *LocalBackupStore) AppendLog(e domain.LogEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.OpenFile(s.logPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(e)
	fmt.Fprintf(f, "%s\n", b)
}

// RecentLog returns up to limit entries, newest first.
func (s *LocalBackupStore) RecentLog(limit int) []domain.LogEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.Open(s.logPath())
	if err != nil {
		return []domain.LogEntry{}
	}
	defer f.Close()
	var all []domain.LogEntry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e domain.LogEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			all = append(all, e)
		}
	}
	out := make([]domain.LogEntry, 0, limit)
	for i := len(all) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, all[i])
	}
	return out
}
