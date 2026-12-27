package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	openpgp "github.com/ProtonMail/go-crypto/openpgp/v2"
)

const releaseBase = "https://github.com/yt-dlp/yt-dlp/releases/latest/download/"

func updateExtractor(ctx context.Context, dir string) error {
	asset := "yt-dlp_linux"
	if os.Getenv("YTDLP_LIBC") == "musl" {
		asset = "yt-dlp_musllinux"
	}
	switch runtime.GOARCH {
	case "amd64":
	case "arm64":
		asset += "_aarch64"
	default:
		return fmt.Errorf("unsupported yt-dlp architecture %s", runtime.GOARCH)
	}
	client := &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) > 10 {
			return fmt.Errorf("invalid release redirect")
		}
		return nil
	}}
	var sums, sig bytes.Buffer
	if err := fetchRelease(ctx, client, "SHA2-256SUMS", &sums, 1<<20); err != nil {
		return err
	}
	if err := fetchRelease(ctx, client, "SHA2-256SUMS.sig", &sig, 64<<10); err != nil {
		return err
	}
	digest, err := verifiedDigest(sums.Bytes(), sig.Bytes(), asset)
	if err != nil {
		return err
	}
	return installExtractor(ctx, dir, digest, func(w io.Writer) error {
		log.Printf("Downloading verified release asset %s", asset)
		return fetchRelease(ctx, client, asset, w, 128<<20)
	})
}

func fetchRelease(ctx context.Context, client *http.Client, name string, w io.Writer, limit int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseBase+name, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", name, res.Status)
	}
	n, err := io.Copy(w, io.LimitReader(res.Body, limit+1))
	if n > limit {
		return fmt.Errorf("%s exceeded size limit", name)
	}
	return err
}

func verifiedDigest(sums, sig []byte, asset string) (string, error) {
	keys, err := openpgp.ReadArmoredKeyRing(strings.NewReader(signingKey))
	if err != nil {
		return "", err
	}
	if _, _, err := openpgp.VerifyDetachedSignature(keys, bytes.NewReader(sums), bytes.NewReader(sig), nil); err != nil {
		return "", fmt.Errorf("yt-dlp signature: %w", err)
	}
	for _, line := range strings.Split(string(sums), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == asset {
			if digest, e := hex.DecodeString(fields[0]); e == nil && len(digest) == sha256.Size {
				return hex.EncodeToString(digest), nil
			}
		}
	}
	return "", fmt.Errorf("no signed checksum for %s", asset)
}

func installExtractor(ctx context.Context, dir, digest string, download func(io.Writer) error) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	dest := filepath.Join(dir, "yt-dlp")
	hash := sha256.New()
	if f, err := os.Open(dest); err == nil {
		info, statErr := f.Stat()
		_, readErr := io.Copy(hash, f)
		f.Close()
		if statErr == nil && info.Mode()&0100 != 0 && readErr == nil && hex.EncodeToString(hash.Sum(nil)) == digest {
			log.Print("yt-dlp is current")
			return nil
		}
		hash.Reset()
	}
	f, err := os.CreateTemp(dir, ".yt-dlp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = download(io.MultiWriter(f, hash))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if hex.EncodeToString(hash.Sum(nil)) != digest {
		return fmt.Errorf("yt-dlp checksum mismatch")
	}
	// Group access is needed only for a shared setgid tools directory.
	mode := os.FileMode(0700)
	if info, e := os.Stat(dir); e == nil && info.Mode()&os.ModeSetgid != 0 {
		mode = 0750
	}
	if err = os.Chmod(f.Name(), mode); err != nil {
		return err
	}
	probe, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probe, f.Name(), "--ignore-config", "--version")
	cmd.Env = toolEnv(dir)
	cmd.WaitDelay = time.Second
	version, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("yt-dlp startup test: %w", err)
	}
	if err = os.Rename(f.Name(), dest); err != nil {
		return err
	}
	log.Printf("Installed yt-dlp %s", strings.TrimSpace(string(version)))
	return nil
}
