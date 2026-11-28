package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"io"
)

type AES256GCMCipher struct {
	aead cipher.AEAD
}

func NewAES256GCPCipher(key []byte) (*AES256GCMCipher, error) {
	if len(key) != 32 {
		return nil, ErrInvalidKeyLength
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &AES256GCMCipher{aead}, nil
}

func (c *AES256GCMCipher) Encrypt(plaintext []byte, aad []byte) ([]byte, error) {
	nonceSize := c.aead.NonceSize()
	buf := make([]byte, nonceSize, nonceSize+len(plaintext)+c.aead.Overhead())
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return nil, err
	}
	return c.aead.Seal(buf, buf, plaintext, aad), nil
}

func (c *AES256GCMCipher) Decrypt(ciphertextWithNonce []byte, aad []byte) ([]byte, error) {
	nonceSize := c.aead.NonceSize()
	if len(ciphertextWithNonce) < nonceSize+c.aead.Overhead() {
		return nil, ErrDecryptionFailed
	}
	nonce := ciphertextWithNonce[:nonceSize]
	ciphertext := ciphertextWithNonce[nonceSize:]
	plaintext, err := c.aead.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, ErrDecryptionFailed
	}
	return plaintext, nil
}
