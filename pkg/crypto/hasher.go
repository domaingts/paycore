package crypto

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const (
	DefaultPBKDFIterations = 210_000
	pbkdf2SaltBytes        = 16
	pbkdf2KeyBytes         = 32
)

type PBKDF2Hasher struct {
	iterations int
}

func NewPBKDF2Hasher(iterations int) *PBKDF2Hasher {
	if iterations <= 0 {
		iterations = DefaultPBKDFIterations
	}
	return &PBKDF2Hasher{iterations}
}

func (h *PBKDF2Hasher) Hash(secret string) (string, error) {
	salt := make([]byte, pbkdf2SaltBytes)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return "", err
	}
	dk, err := pbkdf2.Key(sha256.New, secret, salt, h.iterations, pbkdf2KeyBytes)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("$pbkdf2-sha256$i=%d$%s$%s",
		h.iterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(dk),
	), nil
}

func (h *PBKDF2Hasher) Verify(secret, encodedHash string) error {
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 5 || parts[1] != "pbkdf2-sha256" || !strings.HasPrefix(parts[2], "i=") {
		return ErrMalformedHash
	}

	iter, err := strconv.Atoi(strings.TrimPrefix(parts[2], "i="))
	if err != nil || iter <= 0 {
		return ErrMalformedHash
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(salt) == 0 {
		return ErrMalformedHash
	}
	expectedDK, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(expectedDK) == 0 {
		return ErrMalformedHash
	}

	actualDK, err := pbkdf2.Key(sha256.New, secret, salt, iter, len(expectedDK))
	if err != nil {
		return err
	}

	if subtle.ConstantTimeCompare(actualDK, expectedDK) != 1 {
		return ErrPasswordMismatch
	}
	return nil
}

func ComputeHMACSHA256Hex(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

func VerifyHMACSHA256Hex(secret string, payload []byte, expectedHexSig string) bool {
	expectedBytes, err := hex.DecodeString(expectedHexSig)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(payload)
	return hmac.Equal(mac.Sum(nil), expectedBytes)
}
