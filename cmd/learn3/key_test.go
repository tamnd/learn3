package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestSecretKey(t *testing.T) {
	name := filepath.Join(t.TempDir(), keyFile)
	first, err := secretKey(name)
	if err != nil || len(first) != 32 || bytes.Equal(first, make([]byte, 32)) {
		t.Fatalf("the first key has %d bytes: %v", len(first), err)
	}
	if again, err := secretKey(name); err != nil || !bytes.Equal(again, first) {
		t.Errorf("the key is not the same at the next start: %v", err)
	}
	if info, err := os.Stat(name); err != nil || info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("other people can read the key: %v %v", info.Mode(), err)
	}
	if err := os.WriteFile(name, first[:20], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := secretKey(name); err == nil {
		t.Error("a short key is no error")
	}
}
