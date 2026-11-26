// Package fetch downloads files over HTTPS (honouring HTTPS_PROXY) and verifies checksums.
package fetch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

var client = &http.Client{Timeout: 10 * time.Minute}

// Text fetches a small text resource.
func Text(url string) (string, int, error) {
	resp, err := client.Get(url)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", resp.StatusCode, err
	}
	if resp.StatusCode != http.StatusOK {
		return "", resp.StatusCode, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return string(b), resp.StatusCode, nil
}

// File downloads url into dst and returns its sha256.
func File(url, dst string) (string, error) {
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	f, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Checksum reads a published checksum file and returns the hash. It accepts both
// the bare "<hash>" form and the "<hash>  <filename>" form; with several lines it
// picks the one naming wantName.
func Checksum(url, wantName string) (string, error) {
	body, _, err := Text(url)
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimSpace(body), "\n")
	for _, l := range lines {
		fields := strings.Fields(l)
		if len(fields) == 0 {
			continue
		}
		if len(fields) == 1 || len(lines) == 1 || strings.HasSuffix(strings.TrimPrefix(fields[len(fields)-1], "*"), wantName) {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("no checksum for %s in %s", wantName, url)
}
