package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/tink-crypto/tink-go/v2/insecurecleartextkeyset"
	"github.com/tink-crypto/tink-go/v2/keyset"
	"github.com/tink-crypto/tink-go/v2/streamingaead"
	"golang.org/x/crypto/argon2"
)

// A backup file is encrypted with a key of its own, which is at its beginning, encrypted with a key made from the password:
//
//	"GEOPULSE-GPB\0", version, memory, iterations, lanes (4 bytes each), salt (16), nonce (12), length of the key (4), key, data
//
// The data is a stream of the Tink library, which notices when something is changed, missing or in another order.
const (
	magic      = "GEOPULSE-GPB\x00"
	saltSize   = 16
	nonceSize  = 12
	prefixSize = len(magic) + 16 + saltSize + nonceSize
	mostKey    = 16384
)

// parameters are the version of the format and those of Argon2id. No others are accepted: they decide how much memory is used.
var parameters = [4]uint32{1, 64 << 10, 3, 1}

// failure is a reason administrators may see. Everything else that goes wrong is only for the log.
type failure string

func (f failure) Error() string { return string(f) }

const errPassword = failure("Incorrect backup password or damaged backup")

// encrypt returns a writer that must be closed for the file to be complete.
func encrypt(file io.Writer, password string) (io.WriteCloser, error) {
	prefix := []byte(magic)
	for _, p := range parameters {
		prefix = binary.BigEndian.AppendUint32(prefix, p)
	}
	random := make([]byte, saltSize+nonceSize)
	rand.Read(random)
	prefix = append(prefix, random...)

	key, err := keyset.NewHandle(streamingaead.AES256GCMHKDF1MBKeyTemplate())
	if err != nil {
		return nil, err
	}
	var plain bytes.Buffer
	if err := insecurecleartextkeyset.Write(key, keyset.NewBinaryWriter(&plain)); err != nil {
		return nil, err
	}
	gcm, err := keyOf(password, prefix)
	if err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nil, prefix[prefixSize-nonceSize:], plain.Bytes(), prefix)
	header := append(binary.BigEndian.AppendUint32(prefix, uint32(len(sealed))), sealed...)
	if _, err := file.Write(header); err != nil {
		return nil, err
	}
	stream, err := streamingaead.New(key)
	if err != nil {
		return nil, err
	}
	return stream.NewEncryptingWriter(file, header)
}

func decrypt(file io.Reader, password string) (io.Reader, error) {
	header := make([]byte, prefixSize+4)
	if _, err := io.ReadFull(file, header); err != nil || string(header[:len(magic)]) != magic {
		return nil, failure("Unsupported backup format. Only encrypted .gpb backups are supported.")
	}
	for i, want := range parameters {
		if binary.BigEndian.Uint32(header[len(magic)+4*i:]) != want {
			return nil, failure("Unsupported backup encryption parameters")
		}
	}
	size := binary.BigEndian.Uint32(header[prefixSize:])
	if size < 16 || size > mostKey {
		return nil, failure("Invalid backup key envelope")
	}
	sealed := make([]byte, size)
	if _, err := io.ReadFull(file, sealed); err != nil {
		return nil, failure("Truncated backup key envelope")
	}
	prefix := header[:prefixSize]
	gcm, err := keyOf(password, prefix)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, prefix[prefixSize-nonceSize:], sealed, prefix)
	if err != nil {
		return nil, errPassword
	}
	key, err := insecurecleartextkeyset.Read(keyset.NewBinaryReader(bytes.NewReader(plain)))
	if err != nil {
		return nil, errPassword
	}
	stream, err := streamingaead.New(key)
	if err != nil {
		return nil, fmt.Errorf("key of the backup: %w", err)
	}
	r, err := stream.NewDecryptingReader(file, append(header, sealed...))
	return damaged{r}, err
}

// keyOf makes the key that encrypts the one of the file. It takes 64 MB of memory and a moment.
func keyOf(password string, prefix []byte) (cipher.AEAD, error) {
	if password == "" {
		return nil, errors.New("a backup needs a password")
	}
	salt := prefix[prefixSize-nonceSize-saltSize : prefixSize-nonceSize]
	block, err := aes.NewCipher(argon2.IDKey([]byte(password), salt, parameters[2], parameters[1], uint8(parameters[3]), 32))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// damaged says in words what an error while decrypting means.
type damaged struct{ io.Reader }

func (d damaged) Read(p []byte) (int, error) {
	n, err := d.Reader.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = errPassword
	}
	return n, err
}
