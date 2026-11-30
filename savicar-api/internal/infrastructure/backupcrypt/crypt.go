// Package backupcrypt encrypts backup archives before they leave the machine.
//
// Format: "SVBK" | version(1) | noncePrefix(7) | chunk...
// Each chunk holds up to 64 KiB of plaintext sealed with AES-256-GCM. The nonce
// is noncePrefix | chunkCounter(4, big endian) | lastFlag(1), and the header is
// the additional data, so chunks cannot be reordered, dropped from the end or
// spliced from another file without the authentication failing.
//
// Keys are derived per workshop from a master secret that only the Savicar
// owner holds (see TenantKey), so one workshop's key opens nothing else.
package backupcrypt

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	magic          = "SVBK"
	version        = 1
	chunkSize      = 64 * 1024
	noncePrefixLen = 7
	headerLen      = len(magic) + 1 + noncePrefixLen
	KeyLen         = 32
)

var ErrCorrupt = errors.New("backup corrompido, truncado ou chave incorreta")

// TenantToken is the credential a workshop presents to the upload Worker.
// The Worker recomputes it with the same master secret.
func TenantToken(master, tenantID string) string {
	m := hmac.New(sha256.New, []byte(master))
	m.Write([]byte("token:" + tenantID))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// TenantKey is the workshop's encryption key.
func TenantKey(master, tenantID string) []byte {
	m := hmac.New(sha256.New, []byte(master))
	m.Write([]byte("key:" + tenantID))
	return m.Sum(nil)
}

// ParseKey decodes a base64 (standard or URL, padded or not) 32-byte key.
func ParseKey(s string) ([]byte, error) {
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			if len(b) != KeyLen {
				return nil, fmt.Errorf("a chave deve ter %d bytes, tem %d", KeyLen, len(b))
			}
			return b, nil
		}
	}
	return nil, errors.New("chave não está em base64")
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != KeyLen {
		return nil, fmt.Errorf("a chave deve ter %d bytes", KeyLen)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func nonce(prefix []byte, counter uint32, last bool) []byte {
	n := make([]byte, 12)
	copy(n, prefix)
	binary.BigEndian.PutUint32(n[noncePrefixLen:], counter)
	if last {
		n[11] = 1
	}
	return n
}

// Encrypt streams src to dst.
func Encrypt(dst io.Writer, src io.Reader, key []byte) error {
	gcm, err := newGCM(key)
	if err != nil {
		return err
	}
	header := make([]byte, headerLen)
	copy(header, magic)
	header[len(magic)] = version
	prefix := header[len(magic)+1:]
	if _, err := rand.Read(prefix); err != nil {
		return err
	}
	if _, err := dst.Write(header); err != nil {
		return err
	}

	cur, nxt := make([]byte, chunkSize), make([]byte, chunkSize)
	n, rerr := io.ReadFull(src, cur)
	var counter uint32
	for {
		if rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF {
			return rerr
		}
		last := rerr != nil // short or empty read: this is the final chunk
		var nn int
		var nerr error
		if !last {
			nn, nerr = io.ReadFull(src, nxt)
			if nerr == io.EOF {
				last = true // exact multiple of the chunk size
			}
		}
		if _, err := dst.Write(gcm.Seal(nil, nonce(prefix, counter, last), cur[:n], header)); err != nil {
			return err
		}
		if last {
			return nil
		}
		counter++
		cur, nxt = nxt, cur
		n, rerr = nn, nerr
	}
}

// Decrypt streams src to dst, failing if the data was altered or cut short.
func Decrypt(dst io.Writer, src io.Reader, key []byte) error {
	gcm, err := newGCM(key)
	if err != nil {
		return err
	}
	header := make([]byte, headerLen)
	if _, err := io.ReadFull(src, header); err != nil {
		return ErrCorrupt
	}
	if string(header[:len(magic)]) != magic || header[len(magic)] != version {
		return errors.New("não é um backup Savicar criptografado")
	}
	prefix := header[len(magic)+1:]

	size := chunkSize + gcm.Overhead()
	cur, nxt := make([]byte, size), make([]byte, size)
	n, rerr := io.ReadFull(src, cur)
	var counter uint32
	for {
		if rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF {
			return rerr
		}
		if n < gcm.Overhead() {
			return ErrCorrupt // nothing left, or a stub shorter than a tag
		}
		last := rerr != nil
		var nn int
		var nerr error
		if !last {
			nn, nerr = io.ReadFull(src, nxt)
			if nerr == io.EOF {
				last = true
			}
		}
		plain, err := gcm.Open(nil, nonce(prefix, counter, last), cur[:n], header)
		if err != nil {
			return ErrCorrupt
		}
		if _, err := dst.Write(plain); err != nil {
			return err
		}
		if last {
			return nil
		}
		counter++
		cur, nxt = nxt, cur
		n, rerr = nn, nerr
	}
}
