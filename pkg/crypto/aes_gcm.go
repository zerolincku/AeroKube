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
type Cipher struct{ aead cipher.AEAD }

// NewCipher 根据给定密钥文本构造 AES-256-GCM 加解密器（支持 64 字符 Hex、32 字节 Base64 或口令 SHA-256 派生）。
func NewCipher(rawKey string) (*Cipher, error) {
	s := strings.TrimSpace(rawKey)
	if s == "" {
		return nil, ErrEmptyKey
	}
	sum := sha256.Sum256([]byte(s))
	key := sum[:]
	if b, err := hex.DecodeString(s); len(s) == 64 && err == nil && len(b) == 32 {
		key = b
	} else if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) == 32 {
		key = b
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return &Cipher{aead: aead}, nil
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
	n := c.aead.NonceSize()
	if len(ciphertext) < n+c.aead.Overhead() {
		return nil, ErrCiphertextTooShort
	}
	plain, err := c.aead.Open(nil, ciphertext[:n], ciphertext[n:], nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt ciphertext: %w", err)
	}
	return plain, nil
}
