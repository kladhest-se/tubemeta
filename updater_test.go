package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallExtractor(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tools")
	path := filepath.Join(dir, "yt-dlp")
	var downloads int
	install := func(expected, actual string) error {
		return installExtractor(context.Background(), dir, fmt.Sprintf("%x", sha256.Sum256([]byte(expected))), func(w io.Writer) error {
			downloads++
			_, err := io.WriteString(w, actual)
			return err
		})
	}
	check := func(want string) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("installed %q: %v", got, err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 {
			t.Fatalf("staging files: %v %v", entries, err)
		}
	}
	first := "#!/bin/sh\necho 1\n"
	next := "#!/bin/sh\necho 2\n"
	broken := "#!/bin/sh\nexit 1\n"
	if err := install(first, first); err != nil {
		t.Fatal(err)
	}
	check(first)
	if err := install(first, ""); err != nil || downloads != 1 {
		t.Fatal("unnecessary download", err)
	}
	if err := install(next, "partial"); err == nil {
		t.Fatal("accepted corrupt update")
	}
	check(first)
	if err := install(broken, broken); err == nil {
		t.Fatal("accepted failed version probe")
	}
	check(first)
	if err := install(next, next); err != nil {
		t.Fatal(err)
	}
	check(next)
}
func TestUnsignedUpdateRejected(t *testing.T) {
	if _, err := verifiedDigest([]byte("unsig"), nil, "yt-dlp_linux"); err == nil {
		t.Fatal("accepted unsigned release")
	}
}
