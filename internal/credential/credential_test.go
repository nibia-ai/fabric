package credential

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestStoreSetGetDelete(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	// Get on missing node returns not-ok.
	if _, ok := s.Get("nope"); ok {
		t.Fatal("expected not-ok for missing node")
	}

	// Set and get.
	c := Credential{
		NodeID:    "node-abc",
		Username:  "alice",
		Password:  "hunter2",
		KeyPath:   "/home/alice/.ssh/id_ed25519",
		UpdatedAt: time.Now().UTC(),
	}
	if err := s.Set(c); err != nil {
		t.Fatal(err)
	}

	got, ok := s.Get("node-abc")
	if !ok {
		t.Fatal("expected stored credential")
	}
	if got.Username != "alice" || got.Password != "hunter2" || got.KeyPath != "/home/alice/.ssh/id_ed25519" {
		t.Fatalf("unexpected credential: %+v", got)
	}

	// List returns summaries without secrets.
	summaries := s.List()
	if len(summaries) != 1 {
		t.Fatalf("expected 1 summary, got %d", len(summaries))
	}
	if summaries[0].NodeID != "node-abc" || summaries[0].Username != "alice" {
		t.Fatalf("unexpected summary: %+v", summaries[0])
	}
	if !summaries[0].HasPassword || !summaries[0].HasKey {
		t.Fatal("expected has_password and has_key true")
	}

	// Delete.
	if !s.Delete("node-abc") {
		t.Fatal("expected delete to return true")
	}
	if _, ok := s.Get("node-abc"); ok {
		t.Fatal("expected credential to be deleted")
	}
	if s.Delete("node-abc") {
		t.Fatal("expected delete on missing to return false")
	}
	if len(s.List()) != 0 {
		t.Fatal("expected empty list after delete")
	}
}

func TestStorePersistence(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set(Credential{NodeID: "node-1", Username: "bob", Password: "secret"}); err != nil {
		t.Fatal(err)
	}

	// Re-open the store; credentials must survive and decrypt.
	s2, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := s2.Get("node-1")
	if !ok {
		t.Fatal("expected credential to persist across store reopen")
	}
	if got.Password != "secret" || got.Username != "bob" {
		t.Fatalf("decrypted credential mismatch: %+v", got)
	}

	// Key file should exist with mode 0600 (Unix only; Windows does not enforce).
	keyPath := filepath.Join(dir, keyFileName)
	fi, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode=%o want 0600", fi.Mode().Perm())
	}

	// Store file should exist with mode 0600 (Unix only; Windows does not enforce).
	storePath := filepath.Join(dir, storeFileName)
	fi, err = os.Stat(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("store file mode=%o want 0600", fi.Mode().Perm())
	}
}
