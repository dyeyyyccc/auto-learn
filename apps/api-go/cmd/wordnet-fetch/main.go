// Command wordnet-fetch downloads the WordNet database the dictionary reads.
//
//	go run ./cmd/wordnet-fetch [directory]
//
// It fetches the same wordnet-db release the TypeScript API installs, checks
// it against the checksum in pnpm-lock.yaml, and unpacks the eight files the
// API uses, plus the licence, into the directory (default "wordnet").
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	source = "https://registry.npmjs.org/wordnet-db/-/wordnet-db-3.1.14.tgz"
	// The integrity pnpm-lock.yaml records for wordnet-db@3.1.14.
	sha512sum = "zVyFsvE+mq9MCmwXUWHIcpfbrHHClZWZiVOzKSxNJruIcFn2RbY55zkhiAMMxM8zCVSmtNiViq8FsAZSFpMYag=="
)

var wanted = map[string]string{
	"package/LICENSE":         "LICENSE",
	"package/dict/index.adv":  "index.adv",
	"package/dict/index.adj":  "index.adj",
	"package/dict/index.verb": "index.verb",
	"package/dict/index.noun": "index.noun",
	"package/dict/data.adv":   "data.adv",
	"package/dict/data.adj":   "data.adj",
	"package/dict/data.verb":  "data.verb",
	"package/dict/data.noun":  "data.noun",
}

func main() {
	dir := "wordnet"
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	if err := run(dir); err != nil {
		fmt.Fprintln(os.Stderr, "wordnet-fetch:", err)
		os.Exit(1)
	}
}

func run(dir string) error {
	if present(dir) {
		fmt.Println("WordNet is already in", dir)
		return nil
	}

	client := &http.Client{Timeout: 5 * time.Minute}
	response, err := client.Get(source)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", source, response.Status)
	}
	archive, err := io.ReadAll(io.LimitReader(response.Body, 64<<20))
	if err != nil {
		return err
	}

	sum := sha512.Sum512(archive)
	if base64.StdEncoding.EncodeToString(sum[:]) != sha512sum {
		return errors.New("the download does not match the recorded checksum")
	}

	unzipped, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	files := tar.NewReader(unzipped)
	written := 0
	for {
		header, err := files.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		name, ok := wanted[strings.TrimPrefix(header.Name, "./")]
		if !ok {
			continue
		}
		content, err := io.ReadAll(files)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			return err
		}
		written++
	}
	if written != len(wanted) {
		return fmt.Errorf("the archive held %d of the %d files expected", written, len(wanted))
	}
	fmt.Println("WordNet unpacked into", dir)
	return nil
}

func present(dir string) bool {
	for _, name := range wanted {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return false
		}
	}
	return true
}
