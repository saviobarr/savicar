package backup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	domain "savicar-api/internal/domain/backup"
)

type fakeDumper struct{}

func (fakeDumper) Dump(ctx context.Context, w io.Writer) error {
	_, err := w.Write([]byte("zip"))
	return err
}
func (fakeDumper) Validate(io.ReaderAt, int64) error { return nil }
func (fakeDumper) Restore(context.Context, io.ReaderAt, int64) error {
	return nil
}

type fakeRemote struct {
	calls atomic.Int32
	fail  atomic.Bool
}

func (r *fakeRemote) Enabled() bool { return true }
func (r *fakeRemote) Upload(ctx context.Context, name string, src io.Reader) error {
	r.calls.Add(1)
	if _, err := io.ReadAll(src); err != nil {
		return err
	}
	if r.fail.Load() {
		return errors.New("sem internet")
	}
	return nil
}

// memStore is an in-memory domain.Store.
type memStore struct {
	mu       sync.Mutex
	files    map[string]*memFile
	uploaded map[string]bool
	log      []domain.LogEntry
}

type memFile struct {
	data []byte
	at   time.Time
}

type memWriter struct {
	s    *memStore
	name string
	buf  bytes.Buffer
}

func (w *memWriter) Write(p []byte) (int, error) { return w.buf.Write(p) }
func (w *memWriter) Commit() error {
	w.s.mu.Lock()
	defer w.s.mu.Unlock()
	w.s.files[w.name] = &memFile{data: w.buf.Bytes(), at: time.Now()}
	return nil
}
func (w *memWriter) Abort() {}

type memReader struct{ *bytes.Reader }

func (memReader) Close() error { return nil }

func (s *memStore) Dir() string { return "mem" }
func (s *memStore) Create(name string) (domain.StoreWriter, error) {
	return &memWriter{s: s, name: name}, nil
}
func (s *memStore) List() ([]domain.Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []domain.Info
	for n, f := range s.files {
		out = append(out, domain.Info{Name: n, SizeBytes: int64(len(f.data)), CreatedAt: f.at, Uploaded: s.uploaded[n]})
	}
	return out, nil
}
func (s *memStore) Open(name string) (domain.ReadSeekCloser, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.files[name]
	if !ok {
		return nil, 0, domain.ErrNotFound
	}
	return memReader{bytes.NewReader(f.data)}, int64(len(f.data)), nil
}
func (s *memStore) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.files, name)
	delete(s.uploaded, name)
	return nil
}
func (s *memStore) MarkUploaded(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.uploaded[name] = true
}
func (s *memStore) AppendLog(e domain.LogEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.log = append(s.log, e)
}
func (s *memStore) RecentLog(limit int) []domain.LogEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []domain.LogEntry
	for i := len(s.log) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, s.log[i])
	}
	return out
}

func newSvc(t *testing.T, remote domain.Remote) (*Service, *memStore) {
	t.Helper()
	st := &memStore{files: map[string]*memFile{}, uploaded: map[string]bool{}}
	return NewService(fakeDumper{}, st, domain.Settings{Enabled: true, Hour: 0, Keep: 5}, remote), st
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not met")
}

func TestUploadAfterBackupAndRetry(t *testing.T) {
	remote := &fakeRemote{}
	remote.fail.Store(true)
	svc, _ := newSvc(t, remote)

	if _, err := svc.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return remote.calls.Load() == 1 })
	waitFor(t, func() bool { return len(svc.History(5)) >= 2 }) // backup + failed upload
	if svc.List()[0].Uploaded {
		t.Fatal("must not be marked uploaded after a failure")
	}

	// Within the back-off window an automatic retry stays quiet...
	_ = svc.SyncRemote(context.Background(), false)
	if remote.calls.Load() != 1 {
		t.Fatalf("retried during back-off: %d calls", remote.calls.Load())
	}

	// ...but a manual one goes through once the internet is back.
	remote.fail.Store(false)
	if err := svc.SyncRemote(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if !svc.List()[0].Uploaded {
		t.Fatal("expected uploaded marker")
	}
	// Nothing left to do afterwards.
	before := remote.calls.Load()
	_ = svc.SyncRemote(context.Background(), true)
	if remote.calls.Load() != before {
		t.Fatal("uploaded the same backup twice")
	}
}

func TestPreRestoreCopiesAreNotUploaded(t *testing.T) {
	remote := &fakeRemote{}
	svc, _ := newSvc(t, remote)
	if err := svc.RestoreUpload(context.Background(), io.NopCloser(readerOf("zip"))); err != nil {
		t.Fatal(err)
	}
	_ = svc.SyncRemote(context.Background(), true)
	if remote.calls.Load() != 0 {
		t.Fatal("pre-restore safety copy must stay local")
	}
}

func TestNoRemoteMeansLocalOnly(t *testing.T) {
	svc, _ := newSvc(t, nil)
	if svc.Settings().Remote {
		t.Fatal("remote flag must be off")
	}
	if _, err := svc.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := svc.SyncRemote(context.Background(), true); err != nil {
		t.Fatal(err)
	}
}

type readerOf string

func (r readerOf) Read(p []byte) (int, error) {
	n := copy(p, r)
	if n == 0 {
		return 0, io.EOF
	}
	return n, io.EOF
}
func (r readerOf) Close() error { return nil }
