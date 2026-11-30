// Package crypto 提供基于 AES-256-GCM 的敏感凭据对称加解密能力。
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

var (
	// ErrEmptyKey 表示未提供有效主密钥材料。
	ErrEmptyKey = errors.New("encryption key must not be empty")
	// ErrCiphertextTooShort 表示密文长度不足以包含 GCM Nonce 与认证标签。
	ErrCiphertextTooShort = errors.New("ciphertext is too short")
)

// Cipher 封装 AES-256-GCM AEAD 加解密器。
type Cipher struct {
	aead cipher.AEAD
}

// NewCipher 根据给定密钥文本构造 AES-256-GCM 加解密器。
// 支持 64 字符 Hex、解码后为 32 字节的 Base64，或任意非空口令（通过 SHA-256 派生为 32 字节密钥）。
func NewCipher(rawKey string) (*Cipher, error) {
	trimmed := strings.TrimSpace(rawKey)
	if trimmed == "" {
		return nil, ErrEmptyKey
	}

	keyBytes := parseOrDeriveKey(trimmed)
	block, err := aes.NewCipher(keyBytes)
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return &Cipher{aead: aead}, nil
}

func parseOrDeriveKey(trimmed string) []byte {
	if len(trimmed) == 64 {
		if decoded, err := hex.DecodeString(trimmed); err == nil && len(decoded) == 32 {
			return decoded
		}
	}
	if decoded, err := base64.StdEncoding.DecodeString(trimmed); err == nil && len(decoded) == 32 {
		return decoded
	}
	sum := sha256.Sum256([]byte(trimmed))
	return sum[:]
}

// Encrypt 使用随机 12 字节 Nonce 加密明文，返回 [nonce || ciphertext || tag]。
func (c *Cipher) Encrypt(plaintext []byte) ([]byte, error) {
	if c == nil || c.aead == nil {
		return nil, ErrEmptyKey
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}
	return c.aead.Seal(nonce, nonce, plaintext, nil), nil
}

// Decrypt 验证并解密由 Encrypt 生成的密文。
func (c *Cipher) Decrypt(ciphertext []byte) ([]byte, error) {
	if c == nil || c.aead == nil {
		return nil, ErrEmptyKey
	}
	nonceSize := c.aead.NonceSize()
	if len(ciphertext) < nonceSize+c.aead.Overhead() {
		return nil, ErrCiphertextTooShort
	}
	nonce := ciphertext[:nonceSize]
	sealed := ciphertext[nonceSize:]
	plain, err := c.aead.Open(nil, nonce, sealed, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt ciphertext: %w", err)
	}
	return plain, nil
}
