// Package backup defines the ports used to export and restore the whole
// database as a single archive file.
package backup

import (
	"context"
	"errors"
	"io"
	"time"
)

var (
	ErrInvalidName    = errors.New("nome de backup inválido")
	ErrNotFound       = errors.New("backup não encontrado")
	ErrBusy           = errors.New("já existe um backup ou restauração em andamento")
	ErrInvalidArchive = errors.New("arquivo de backup inválido")
)

// Info describes one backup archive stored on disk.
type Info struct {
	Name      string    `json:"name"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
	Uploaded  bool      `json:"uploaded"` // copy already stored remotely
}

// LogEntry is one line of the backup history.
type LogEntry struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"` // "backup" | "restore" | "upload"
	Success bool      `json:"success"`
	File    string    `json:"file,omitempty"`
	Message string    `json:"message,omitempty"`
}

// Dumper exports/imports the database. The archive layout is private to the
// implementation; callers treat it as an opaque stream.
type Dumper interface {
	// Dump writes a complete archive of the database to w.
	Dump(ctx context.Context, w io.Writer) error
	// Validate checks that r is an archive this Dumper can restore, without touching the database.
	Validate(r io.ReaderAt, size int64) error
	// Restore replaces the database content with the archive in r.
	Restore(ctx context.Context, r io.ReaderAt, size int64) error
}

// Store keeps archives and the history log.
type Store interface {
	Dir() string
	// Create opens a new archive for writing. Commit publishes it atomically
	// under its final name, Abort discards it.
	Create(name string) (StoreWriter, error)
	List() ([]Info, error)
	Open(name string) (ReadSeekCloser, int64, error)
	Delete(name string) error
	// MarkUploaded records that name has a remote copy.
	MarkUploaded(name string)
	AppendLog(e LogEntry)
	RecentLog(limit int) []LogEntry
}

type StoreWriter interface {
	io.Writer
	Commit() error
	Abort()
}

type ReadSeekCloser interface {
	io.ReaderAt
	io.Reader
	io.Seeker
	io.Closer
}

// Remote keeps an off-machine copy of an archive. Implementations are
// responsible for encrypting before the data leaves the machine.
type Remote interface {
	Enabled() bool
	Upload(ctx context.Context, name string, src io.Reader) error
}

// Settings controls the automatic routine.
type Settings struct {
	Enabled bool   `json:"enabled"`
	Remote  bool   `json:"remote"` // off-machine copy configured
	Hour    int    `json:"hour"`   // 0-23, local time
	Keep    int    `json:"keep"`   // archives to retain
	Dir     string `json:"dir"`
}
