package remotebackup

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"savicar-api/internal/infrastructure/backupcrypt"
)

// redirect sends every request to the fake server, keeping the original host
// visible to the handler so one server can play both the Worker and Google.
type redirect struct{ target string }

func (r redirect) RoundTrip(req *http.Request) (*http.Response, error) {
	req2 := req.Clone(req.Context())
	req2.Header.Set("X-Orig-Host", req.URL.Host)
	req2.URL.Scheme = "http"
	req2.URL.Host = r.target
	return http.DefaultTransport.RoundTrip(req2)
}

func newRemote(t *testing.T, h http.Handler) (*WorkerRemote, []byte) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	key := backupcrypt.TenantKey("master-secret-master-secret", "oficina-a")
	return &WorkerRemote{
		baseURL:  "https://backup.example.test",
		tenantID: "oficina-a",
		token:    backupcrypt.TenantToken("master-secret-master-secret", "oficina-a"),
		key:      key,
		client:   &http.Client{Transport: redirect{target: srv.Listener.Addr().String()}},
	}, key
}

func TestUploadEncryptsAndSendsToGoogle(t *testing.T) {
	plain := bytes.Repeat([]byte("dados do cliente 123.456.789-00 "), 5000)
	var uploaded []byte
	var sessionBody struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}

	remote, key := newRemote(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("X-Orig-Host") == "backup.example.test" && r.URL.Path == "/v1/session":
			if r.Header.Get("Authorization") != "Bearer "+backupcrypt.TenantToken("master-secret-master-secret", "oficina-a") ||
				r.Header.Get("X-Tenant-Id") != "oficina-a" {
				http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			json.NewDecoder(r.Body).Decode(&sessionBody)
			json.NewEncoder(w).Encode(map[string]string{"upload_url": "https://www.googleapis.com/upload/x?id=1"})
		case r.Header.Get("X-Orig-Host") == "www.googleapis.com" && r.Method == http.MethodPut:
			uploaded, _ = io.ReadAll(r.Body)
			if r.ContentLength != int64(len(uploaded)) {
				t.Errorf("content-length %d != body %d", r.ContentLength, len(uploaded))
			}
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))

	if err := remote.Upload(context.Background(), "savicar-backup-1.zip", bytes.NewReader(plain)); err != nil {
		t.Fatal(err)
	}
	if sessionBody.Name != "savicar-backup-1.zip.enc" || sessionBody.Size != int64(len(uploaded)) {
		t.Fatalf("session body wrong: %+v (uploaded %d)", sessionBody, len(uploaded))
	}
	if bytes.Contains(uploaded, []byte("dados do cliente")) {
		t.Fatal("plaintext leaked in upload")
	}
	var out bytes.Buffer
	if err := backupcrypt.Decrypt(&out, bytes.NewReader(uploaded), key); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), plain) {
		t.Fatal("decrypted upload differs from original")
	}
}

func TestUploadRejectsBadAuthAndForeignHost(t *testing.T) {
	remote, _ := newRemote(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
	}))
	if err := remote.Upload(context.Background(), "x.zip", bytes.NewReader([]byte("a"))); err == nil {
		t.Fatal("expected error on 401")
	}

	remote2, _ := newRemote(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"upload_url": "https://evil.example.com/steal"})
	}))
	if err := remote2.Upload(context.Background(), "x.zip", bytes.NewReader([]byte("a"))); err == nil {
		t.Fatal("upload to a non-Google host must be refused")
	}
}
