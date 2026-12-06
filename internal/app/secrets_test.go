package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewBootstrapCodeShape(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 64; i++ {
		code, err := NewBootstrapCode()
		if err != nil {
			t.Fatalf("NewBootstrapCode: %v", err)
		}
		if len(code) != 9 || code[4] != '-' {
			t.Fatalf("code %q is not XXXX-XXXX", code)
		}
		for _, r := range strings.ReplaceAll(code, "-", "") {
			if !strings.ContainsRune(bootstrapAlphabet, r) {
				t.Fatalf("code %q contains %q outside the safe alphabet", code, r)
			}
		}
		if seen[code] {
			t.Fatalf("duplicate bootstrap code generated: %q", code)
		}
		seen[code] = true
	}
}

func TestBootstrapCodesEqualNormalizesInput(t *testing.T) {
	stored := "ABCD-EFGH"
	for _, candidate := range []string{"ABCD-EFGH", "abcdefgh", "abcd efgh", " AbCd-EfGh "} {
		if !BootstrapCodesEqual(stored, candidate) {
			t.Errorf("BootstrapCodesEqual(%q, %q) = false, want true", stored, candidate)
		}
	}
	for _, candidate := range []string{"", "ABCD-EFGI", "ABCDEFG", "ABCD-EFGHJ"} {
		if BootstrapCodesEqual(stored, candidate) {
			t.Errorf("BootstrapCodesEqual(%q, %q) = true, want false", stored, candidate)
		}
	}
}

func TestSecretStoreCreatesFileWith0600(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "secrets.json")
	secrets, err := OpenSecretStore(path)
	if err != nil {
		t.Fatalf("OpenSecretStore: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat secrets: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("secrets mode = %o, want 600", perm)
	}
	if err := secrets.Ready(); err != nil {
		t.Fatalf("Ready: %v", err)
	}
}

func TestSecretStoreTightensLoosePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.json")
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatalf("seed secrets: %v", err)
	}
	secrets, err := OpenSecretStore(path)
	if err != nil {
		t.Fatalf("OpenSecretStore: %v", err)
	}
	if !secrets.PermTightened() {
		t.Fatal("PermTightened = false, want true")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat secrets: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("secrets mode = %o, want 600", perm)
	}
}

func TestSecretStoreRejectsBrokenJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("seed secrets: %v", err)
	}
	if _, err := OpenSecretStore(path); err == nil {
		t.Fatal("OpenSecretStore accepted invalid JSON, want error")
	}
	// The broken file must survive: silently replacing it would lose the key.
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read secrets: %v", err)
	}
	if string(contents) != "{not json" {
		t.Fatalf("secrets file was rewritten to %q", contents)
	}
}

func TestSecretStoreLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.json")
	secrets, err := OpenSecretStore(path)
	if err != nil {
		t.Fatalf("OpenSecretStore: %v", err)
	}
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

	generated, err := secrets.EnsureBootstrapCode(now)
	if err != nil || !generated {
		t.Fatalf("EnsureBootstrapCode first = %v, %v", generated, err)
	}
	code := secrets.Snapshot().BootstrapCode
	if code == "" {
		t.Fatal("bootstrap code is empty")
	}
	generated, err = secrets.EnsureBootstrapCode(now)
	if err != nil || generated {
		t.Fatalf("EnsureBootstrapCode second = %v, %v", generated, err)
	}
	if secrets.Snapshot().BootstrapCode != code {
		t.Fatal("EnsureBootstrapCode replaced an unused code")
	}
	if !secrets.VerifyBootstrapCode(strings.ToLower(code)) {
		t.Fatal("VerifyBootstrapCode rejected a case-folded code")
	}

	if err := secrets.SetAPIKey("api-key-value"); err != nil {
		t.Fatalf("SetAPIKey: %v", err)
	}
	if err := secrets.MarkBootstrapUsed(now); err != nil {
		t.Fatalf("MarkBootstrapUsed: %v", err)
	}
	if secrets.VerifyBootstrapCode(code) {
		t.Fatal("VerifyBootstrapCode accepted a consumed code")
	}
	generated, err = secrets.EnsureBootstrapCode(now)
	if err != nil || !generated {
		t.Fatalf("EnsureBootstrapCode after use = %v, %v", generated, err)
	}
	if secrets.Snapshot().BootstrapCode == code {
		t.Fatal("consumed code was not replaced")
	}

	rotated, err := secrets.RotateBootstrapCode(now)
	if err != nil {
		t.Fatalf("RotateBootstrapCode: %v", err)
	}
	if !secrets.VerifyBootstrapCode(rotated) {
		t.Fatal("rotated code does not verify")
	}

	// Reopen: everything persisted.
	reopened, err := OpenSecretStore(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	snapshot := reopened.Snapshot()
	if snapshot.JellyfinAPIKey != "api-key-value" {
		t.Fatalf("persisted key = %q", snapshot.JellyfinAPIKey)
	}
	if snapshot.BootstrapCode != rotated {
		t.Fatalf("persisted code = %q, want %q", snapshot.BootstrapCode, rotated)
	}
	if snapshot.BootstrapCreatedAt == nil || snapshot.BootstrapUsedAt != nil {
		t.Fatalf("persisted timestamps = %#v", snapshot)
	}
	if err := reopened.Ready(); err != nil {
		t.Fatalf("Ready after reopen: %v", err)
	}
}

func TestSecretStoreReadyDetectsLoosePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.json")
	secrets, err := OpenSecretStore(path)
	if err != nil {
		t.Fatalf("OpenSecretStore: %v", err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if err := secrets.Ready(); err == nil {
		t.Fatal("Ready accepted 0644 secrets, want error")
	}
}

func TestSecretStoreMissingDirectoryIsCreated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "b", "secrets.json")
	if _, err := OpenSecretStore(path); err != nil {
		t.Fatalf("OpenSecretStore nested: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("secrets file missing: %v", err)
	}
}
