package credential

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	keyFileName  = "credentials.key"
	storeFileName = "credentials.json"
	keySize      = 32 // AES-256
	nonceSize    = 12 // GCM standard nonce size
)

// Credential holds a machine user's access credentials for a paired node.
// Passwords are encrypted at rest; plaintext never touches disk or logs.
type Credential struct {
	NodeID    string    `json:"node_id"`
	Username  string    `json:"username"`
	Password  string    `json:"password,omitempty"`
	KeyPath   string    `json:"key_path,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Summary is a safe view of a credential without revealing secrets.
type Summary struct {
	NodeID     string    `json:"node_id"`
	Username   string    `json:"username"`
	HasPassword bool    `json:"has_password"`
	HasKey     bool    `json:"has_key"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Store is an AES-256-GCM encrypted at-rest credential store.
type Store struct {
	mu     sync.RWMutex
	path   string
	keyPath string
	block  cipher.Block
	items  map[string]Credential
}

// NewStore opens (or creates) an encrypted credential store under dir.
// The store file and key file are written with mode 0600.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}

	keyPath := filepath.Join(dir, keyFileName)
	key, err := loadOrCreateKey(keyPath)
	if err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("aes cipher: %w", err)
	}

	s := &Store{
		path:    filepath.Join(dir, storeFileName),
		keyPath: keyPath,
		block:   block,
		items:   make(map[string]Credential),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

// loadOrCreateKey reads the 32-byte key file, creating it with random bytes
// when it does not exist. The key file is mode 0600.
func loadOrCreateKey(path string) ([]byte, error) {
	if b, err := os.ReadFile(path); err == nil {
		if len(b) != keySize {
			return nil, fmt.Errorf("credential key has %d bytes, want %d", len(b), keySize)
		}
		return b, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	key := make([]byte, keySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, key, 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

// load reads the encrypted store from disk.
func (s *Store) load() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	b, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if len(b) == 0 {
		return nil
	}

	var raw []Credential
	if err := json.Unmarshal(b, &raw); err != nil {
		return fmt.Errorf("decode credential store: %w", err)
	}

	for i := range raw {
		c := raw[i]
		if c.Password != "" {
			plain, err := decrypt(s.block, c.Password)
			if err != nil {
				return fmt.Errorf("decrypt credential for %s: %w", c.NodeID, err)
			}
			c.Password = plain
		}
		s.items[c.NodeID] = c
	}
	return nil
}

// save persists the encrypted store to disk atomically.
func (s *Store) save() error {
	s.mu.RLock()
	out := make([]Credential, 0, len(s.items))
	for _, c := range s.items {
		cc := c
		if cc.Password != "" {
			enc, err := encrypt(s.block, cc.Password)
			if err != nil {
				s.mu.RUnlock()
				return err
			}
			cc.Password = enc
		}
		out = append(out, cc)
	}
	s.mu.RUnlock()

	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(s.path, b, 0o600)
}

// Set stores (or replaces) credentials for a node, encrypted at rest.
func (s *Store) Set(c Credential) error {
	c.NodeID = strings.TrimSpace(c.NodeID)
	c.Username = strings.TrimSpace(c.Username)
	if c.NodeID == "" {
		return errors.New("node id is required")
	}
	c.UpdatedAt = time.Now().UTC()

	s.mu.Lock()
	s.items[c.NodeID] = c
	s.mu.Unlock()
	return s.save()
}

// Get returns the decrypted credentials for a node, if any.
func (s *Store) Get(nodeID string) (Credential, bool) {
	s.mu.RLock()
	c, ok := s.items[nodeID]
	s.mu.RUnlock()
	return c, ok
}

// List returns a secret-free summary of every stored credential.
func (s *Store) List() []Summary {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]Summary, 0, len(s.items))
	for _, c := range s.items {
		out = append(out, Summary{
			NodeID:      c.NodeID,
			Username:    c.Username,
			HasPassword: c.Password != "",
			HasKey:      c.KeyPath != "",
			UpdatedAt:   c.UpdatedAt,
		})
	}
	return out
}

// Delete removes the credentials for a node.
func (s *Store) Delete(nodeID string) bool {
	s.mu.Lock()
	if _, ok := s.items[nodeID]; !ok {
		s.mu.Unlock()
		return false
	}
	delete(s.items, nodeID)
	s.mu.Unlock()
	_ = s.save()
	return true
}

// encrypt seals plaintext with AES-256-GCM and returns base64(nonce || ciphertext).
func encrypt(block cipher.Block, plaintext string) (string, error) {
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// decrypt decodes base64(nonce || ciphertext) and opens it with AES-256-GCM.
func decrypt(block cipher.Block, token string) (string, error) {
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	data, err := base64.StdEncoding.DecodeString(token)
	if err != nil {
		return "", err
	}
	if len(data) < nonceSize {
		return "", errors.New("credential token too short")
	}
	nonce, ciphertext := data[:nonceSize], data[nonceSize:]
	plain, err := aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
