package session

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"strconv"
)

// keyVersion is the first byte of every blob: room for key rotation later.
const keyVersion byte = 1

func aad(tg int64) []byte { return []byte(strconv.FormatInt(tg, 10)) }

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// seal encrypts plain as version||nonce||ciphertext, binding it to tg via AAD.
func seal(key []byte, tg int64, plain []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append([]byte{keyVersion}, nonce...)
	return gcm.Seal(out, nonce, plain, aad(tg)), nil
}

func open(key []byte, tg int64, blob []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if len(blob) < 1+gcm.NonceSize() || blob[0] != keyVersion {
		return nil, errors.New("session: unknown blob format")
	}
	nonce := blob[1 : 1+gcm.NonceSize()]
	return gcm.Open(nil, nonce, blob[1+gcm.NonceSize():], aad(tg))
}
