// Package remotebackup sends encrypted backups to the Savicar upload Worker,
// which stores them in the owner's Google Drive.
//
// Protocol:
//  1. POST {url}/v1/session  (Authorization: Bearer <token>, X-Tenant-Id)
//     body {"name": "...", "size": N}  ->  {"upload_url": "https://...googleapis.com/..."}
//  2. PUT the encrypted bytes straight to upload_url (Google resumable session).
//
// The file itself never goes through the Worker, and the Google credentials
// never reach this machine.
package remotebackup

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"savicar-api/internal/infrastructure/backupcrypt"
)

type WorkerRemote struct {
	baseURL  string
	tenantID string
	token    string
	key      []byte
	client   *http.Client
}

// NewFromEnv reads BACKUP_UPLOAD_URL, BACKUP_TENANT_ID, BACKUP_UPLOAD_TOKEN and
// BACKUP_KEY. It returns nil (feature off) unless all four are present and valid.
func NewFromEnv() *WorkerRemote {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("BACKUP_UPLOAD_URL")), "/")
	tenant := strings.TrimSpace(os.Getenv("BACKUP_TENANT_ID"))
	token := strings.TrimSpace(os.Getenv("BACKUP_UPLOAD_TOKEN"))
	keyStr := strings.TrimSpace(os.Getenv("BACKUP_KEY"))
	if base == "" && tenant == "" && token == "" && keyStr == "" {
		return nil // not configured: local backups only
	}
	if base == "" || tenant == "" || token == "" || keyStr == "" {
		slog.Warn("backup remoto desativado: configure BACKUP_UPLOAD_URL, BACKUP_TENANT_ID, BACKUP_UPLOAD_TOKEN e BACKUP_KEY")
		return nil
	}
	if u, err := url.Parse(base); err != nil || u.Scheme != "https" {
		slog.Warn("backup remoto desativado: BACKUP_UPLOAD_URL deve ser https")
		return nil
	}
	key, err := backupcrypt.ParseKey(keyStr)
	if err != nil {
		slog.Warn("backup remoto desativado: BACKUP_KEY inválida", "error", err)
		return nil
	}
	return &WorkerRemote{
		baseURL: base, tenantID: tenant, token: token, key: key,
		client: &http.Client{Timeout: 0}, // uploads can be long; ctx bounds them
	}
}

func (w *WorkerRemote) Enabled() bool { return w != nil }

// Upload encrypts src and stores it as name+".enc".
func (w *WorkerRemote) Upload(ctx context.Context, name string, src io.Reader) error {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Minute)
	defer cancel()

	tmp, err := os.CreateTemp("", "svbk-*.enc")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()

	if err := backupcrypt.Encrypt(tmp, src, w.key); err != nil {
		return fmt.Errorf("criptografar: %w", err)
	}
	size, err := tmp.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}

	uploadURL, err := w.openSession(ctx, name+".enc", size)
	if err != nil {
		return err
	}

	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL, tmp)
	if err != nil {
		return err
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := w.client.Do(req)
	if err != nil {
		return fmt.Errorf("enviar ao Drive: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("Drive respondeu %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func (w *WorkerRemote) openSession(ctx context.Context, name string, size int64) (string, error) {
	body, _ := json.Marshal(map[string]any{"name": name, "size": size})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.baseURL+"/v1/session", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+w.token)
	req.Header.Set("X-Tenant-Id", w.tenantID)
	resp, err := w.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("contatar servidor de backup: %w", err)
	}
	defer resp.Body.Close()

	var out struct {
		UploadURL string `json:"upload_url"`
		Error     string `json:"error"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode != http.StatusOK || out.UploadURL == "" {
		msg := out.Error
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
			if len(msg) > 200 {
				msg = msg[:200]
			}
		}
		return "", fmt.Errorf("servidor de backup respondeu %d: %s", resp.StatusCode, msg)
	}

	// Never stream a backup anywhere but Google, whatever the Worker answers.
	u, err := url.Parse(out.UploadURL)
	if err != nil || u.Scheme != "https" || !(u.Hostname() == "googleapis.com" || strings.HasSuffix(u.Hostname(), ".googleapis.com")) {
		return "", fmt.Errorf("endereço de upload inesperado")
	}
	return out.UploadURL, nil
}
