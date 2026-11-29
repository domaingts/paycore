package crypto_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/domaingts/paycore/pkg/crypto"
)

func TestAES256GCMCipherAndAADProtection(t *testing.T) {
	if _, err := crypto.NewAES256GCMCipher([]byte("short-key")); !errors.Is(err, crypto.ErrInvalidKeyLength) {
		t.Fatalf("expected ErrInvalidKeyLength, got %v", err)
	}

	key := []byte("0123456789abcdef0123456789abcdef") // 32 bytes AES-256
	cipher, err := crypto.NewAES256GCMCipher(key)
	if err != nil {
		t.Fatalf("init cipher: %v", err)
	}

	pan := []byte("4111222233334242")
	aliceTokenAAD := []byte("pm_tok_alice_001")

	ct1, err := cipher.Encrypt(pan, aliceTokenAAD)
	if err != nil {
		t.Fatalf("encrypt 1: %v", err)
	}
	ct2, err := cipher.Encrypt(pan, aliceTokenAAD)
	if err != nil {
		t.Fatalf("encrypt 2: %v", err)
	}
	if bytes.Equal(ct1, ct2) {
		t.Fatal("CRITICAL: encrypting identical PAN twice produced identical ciphertext (nonce reuse!)")
	}

	decrypted, err := cipher.Decrypt(ct1, aliceTokenAAD)
	if err != nil || !bytes.Equal(decrypted, pan) {
		t.Fatalf("decrypt failed: got %s, err %v", decrypted, err)
	}

	malloryTokenAAD := []byte("pm_tok_mallory_999")
	if _, err := cipher.Decrypt(ct1, malloryTokenAAD); !errors.Is(err, crypto.ErrDecryptionFailed) {
		t.Fatalf("CRITICAL: AAD swap attack was not detected! err=%v", err)
	}

	tampered := append([]byte(nil), ct1...)
	tampered[len(tampered)-1] ^= 0x01
	if _, err := cipher.Decrypt(tampered, aliceTokenAAD); !errors.Is(err, crypto.ErrDecryptionFailed) {
		t.Fatalf("expected ErrDecryptionFailed on tampered tag, got %v", err)
	}
}

func TestPBKDF2HasherLongSecretAndUpgradeCompatibility(t *testing.T) {
	fastHasher := crypto.NewPBKDF2Hasher(10_000)

	pinHash, err := fastHasher.Hash("839201")
	if err != nil {
		t.Fatalf("hash PIN: %v", err)
	}
	if err := fastHasher.Verify("839201", pinHash); err != nil {
		t.Fatalf("verify valid PIN failed: %v", err)
	}
	if err := fastHasher.Verify("839202", pinHash); !errors.Is(err, crypto.ErrPasswordMismatch) {
		t.Fatalf("expected ErrPasswordMismatch, got %v", err)
	}

	longSecretA := "sec_live_" + strings.Repeat("a", 80) + "X"
	longSecretB := "sec_live_" + strings.Repeat("a", 80) + "Y"
	secretHash, err := fastHasher.Hash(longSecretA)
	if err != nil {
		t.Fatalf("hash long secret: %v", err)
	}
	if err := fastHasher.Verify(longSecretB, secretHash); !errors.Is(err, crypto.ErrPasswordMismatch) {
		t.Fatalf("CRITICAL: >72 byte secret suffix difference was ignored! err=%v", err)
	}

	upgradedHasher := crypto.NewPBKDF2Hasher(50_000)
	if err := upgradedHasher.Verify("839201", pinHash); err != nil {
		t.Fatalf("self-describing PHC hash failed backward verification: %v", err)
	}
}

func TestHMACSHA256Signature(t *testing.T) {
	secret := "whsec_test_998877"
	body := []byte(`{"event":"PAYMENT.CAPTURE.COMPLETED","amount":10000}`)

	sig := crypto.ComputeHMACSHA256Hex(secret, body)
	if !crypto.VerifyHMACSHA256Hex(secret, body, sig) {
		t.Fatal("valid HMAC signature failed verification")
	}
	if crypto.VerifyHMACSHA256Hex(secret, []byte(`{"event":"PAYMENT.CAPTURE.COMPLETED","amount":99999}`), sig) {
		t.Fatal("tampered body passed HMAC verification")
	}
}
