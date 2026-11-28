package crypto

import "errors"

var (
	ErrInvalidKeyLength  = errors.New("crypto: AES-256 key must be exactly 32 bytes")
	ErrDecryptionFailed = errors.New("crypto: ciphertext authentication failed")
	ErrPasswordMismatch = errors.New("crypto: secret hash verification failed")
	ErrMalformedHash    = errors.New("crypto: malformed encoded secret hash")
)

type AEADCipher interface {
	Encrypt(plaintext []byte, aad []byte) (ciphertextWithNonce []byte, err error)
	Decrypt(ciphertextWithNonce []byte, aad []byte) (plaintext []byte, err error)
}

type SecretHasher interface {
	Hash(secret string) (encodedhash string, err error)
	Verify(secret, encodedHash string) error
}
