// Adapted from ayangweb/EcoPaste (Apache-2.0) for EcoPaste on Windows.
package backup

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/haoch1/EcoPaste/internal/i18n"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

// The upstream ECOPASTEBAK2 container authenticates the entire ZIP in one
// operation. Set a separate memory limit, and reuse the buffer in place.
const (
	magic        = "ECOPASTEBAK2"
	maxHeader    = 64 << 10
	maxEncrypted = 512 << 20
	saltSize     = 16
)

type containerHeader struct {
	Salt  []byte `json:"salt"`
	Nonce []byte `json:"nonce"`
}

func encrypted(file *os.File) (bool, error) {
	var prefix [len(magic)]byte
	if _, err := file.ReadAt(prefix[:], 0); err != nil {
		return false, invalid()
	}
	if string(prefix[:]) == magic {
		return true, nil
	}
	if string(prefix[:4]) == "PK\x03\x04" {
		return false, nil
	}
	return false, invalid()
}

func keyFor(ctx context.Context, password string, salt []byte) (cipher.AEAD, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	key := argon2.IDKey([]byte(password), salt, 3, 64*1024, 1, chacha20poly1305.KeySize)
	defer clear(key)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return chacha20poly1305.NewX(key)
}

func encrypt(ctx context.Context, out io.Writer, zipFile *os.File, password string) error {
	size, err := zipFile.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if size <= 0 || size > maxEncrypted {
		return tooLarge()
	}
	header := containerHeader{Salt: make([]byte, saltSize), Nonce: make([]byte, chacha20poly1305.NonceSizeX)}
	if _, err := rand.Read(header.Salt); err != nil {
		return err
	}
	if _, err := rand.Read(header.Nonce); err != nil {
		return err
	}
	encoded, err := json.Marshal(header)
	if err != nil {
		return err
	}
	aead, err := keyFor(ctx, password, header.Salt)
	if err != nil {
		return err
	}
	data := make([]byte, size, size+int64(aead.Overhead()))
	if _, err := io.ReadFull(contextReader{ctx, io.NewSectionReader(zipFile, 0, size)}, data); err != nil {
		return err
	}
	sealed := aead.Seal(data[:0], header.Nonce, data, nil)
	prefix := binary.LittleEndian.AppendUint32([]byte(magic), uint32(len(encoded)))
	if _, err := out.Write(append(prefix, encoded...)); err != nil {
		return err
	}
	_, err = io.Copy(out, contextReader{ctx, bytes.NewReader(sealed)})
	return err
}

func payload(ctx context.Context, file *os.File, password string) (io.ReaderAt, int64, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, invalid()
	}
	protected, err := encrypted(file)
	if err != nil {
		return nil, 0, err
	}
	if !protected {
		if password != "" {
			return nil, 0, invalid()
		}
		return file, info.Size(), nil
	}
	if password == "" {
		return nil, 0, errors.New(i18n.T(i18n.BackupPasswordMissing))
	}
	r := io.NewSectionReader(file, int64(len(magic)), info.Size()-int64(len(magic)))
	var n uint32
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil || n == 0 || n > maxHeader {
		return nil, 0, invalid()
	}
	raw := make([]byte, n)
	if _, err := io.ReadFull(r, raw); err != nil {
		return nil, 0, invalid()
	}
	var header containerHeader
	if err := json.Unmarshal(raw, &header); err != nil || len(header.Salt) != saltSize || len(header.Nonce) != chacha20poly1305.NonceSizeX {
		return nil, 0, errors.New(i18n.T(i18n.BackupInvalidHeader))
	}
	remaining := r.Size() - 4 - int64(n)
	if remaining <= chacha20poly1305.Overhead {
		return nil, 0, invalid()
	}
	if remaining > maxEncrypted+chacha20poly1305.Overhead {
		return nil, 0, tooLarge()
	}
	aead, err := keyFor(ctx, password, header.Salt)
	if err != nil {
		return nil, 0, err
	}
	data := make([]byte, remaining)
	if _, err := io.ReadFull(contextReader{ctx, r}, data); err != nil {
		return nil, 0, err
	}
	plain, err := aead.Open(data[:0], header.Nonce, data, nil)
	if err != nil {
		return nil, 0, errors.New(i18n.T(i18n.BackupWrongPassword))
	}
	return bytes.NewReader(plain), int64(len(plain)), ctx.Err()
}
