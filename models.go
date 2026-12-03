package main

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const baseline = "v1.0"
const releaseAPI = "https://api.github.com/repos/CSSLab/maia-chess/releases/"
const releaseDownload = "https://github.com/CSSLab/maia-chess/releases/download/"
const maxWeightSize = 32 << 20

var tagPattern = regexp.MustCompile(`^v1\.[0-9]+(?:\.[0-9]+)?$`)

type modelSet struct {
	version string
	dir     string
}

type asset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

type release struct {
	Tag    string  `json:"tag_name"`
	Assets []asset `json:"assets"`
}

// The original release predates GitHub's asset digests. Pin the exact
// weights so fresh builds can verify them without using the releases API.
var baselineRelease = release{
	Tag: baseline,
	Assets: []asset{
		{Name: "maia-1100.pb.gz", Size: 1313193, Digest: "sha256:e1cf1cd0c96b8a4fa6a275f4b9fd54ed1ffebf9fe44641b9fceded310e9619c4"},
		{Name: "maia-1200.pb.gz", Size: 1249692, Digest: "sha256:ead4ba953f233ae732999ebc1e2b675378148527ebcfad2f0acbc5e4c224d98e"},
		{Name: "maia-1300.pb.gz", Size: 1244431, Digest: "sha256:36195f87bf4761834baa0bf87472b18509a7261a9d7d6f1a8443261369a733f2"},
		{Name: "maia-1400.pb.gz", Size: 1328977, Digest: "sha256:d5353ea6766356dad2d28920c6692f37a5f30963767f1a3105d33b4d0af011e8"},
		{Name: "maia-1500.pb.gz", Size: 1258199, Digest: "sha256:35ab6f20421d59e1df3b17c5a5016947af4c6761368ef84044a9a9c7619a9a00"},
		{Name: "maia-1600.pb.gz", Size: 1313870, Digest: "sha256:d2c9e5948581acf4b9fc0b1e720c5dc0fe64ce80cfc4a239d3f8a42e1176c876"},
		{Name: "maia-1700.pb.gz", Size: 1313415, Digest: "sha256:d277eacd792d340a30abb464dc65127254e65cac57abca17facc469889b96478"},
		{Name: "maia-1800.pb.gz", Size: 1289431, Digest: "sha256:0031ad7c4256b1fd09fbebd28418d644d68b26cd2a45df4967ccf5c7ec9c4965"},
		{Name: "maia-1900.pb.gz", Size: 1262607, Digest: "sha256:e2f565f42d7cd9f122557e6dc4eb84e5bbaedceda1d404dc485d3611c7c97a12"},
	},
}

func weightName(level int) string {
	return fmt.Sprintf("maia-%d.pb.gz", level)
}

func validLevel(level int) bool {
	return level >= 1100 && level <= 1900 && level%100 == 0
}

func compareVersions(a, b string) int {
	parts := func(tag string) [3]int {
		var result [3]int
		for i, part := range strings.Split(strings.TrimPrefix(tag, "v"), ".") {
			result[i], _ = strconv.Atoi(part)
		}
		return result
	}
	left, right := parts(a), parts(b)
	for i := range left {
		if left[i] != right[i] {
			if left[i] > right[i] {
				return 1
			}
			return -1
		}
	}
	return 0
}

func readModelSet(root, tag string) (modelSet, error) {
	if !tagPattern.MatchString(tag) {
		return modelSet{}, errors.New("invalid Maia release tag")
	}
	set := modelSet{version: tag, dir: filepath.Join(root, tag)}
	for level := 1100; level <= 1900; level += 100 {
		info, err := os.Stat(filepath.Join(set.dir, weightName(level)))
		if err != nil {
			return modelSet{}, err
		}
		if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxWeightSize {
			return modelSet{}, fmt.Errorf("invalid weights for Maia %d", level)
		}
	}
	return set, nil
}

func request(ctx context.Context, client *http.Client, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Maia-Local")
	response, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("GitHub returned HTTP %d", response.StatusCode)
	}
	return response, nil
}

func downloadModels(root, current string, verify func(context.Context, string) error) (modelSet, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	client := &http.Client{Timeout: 45 * time.Second}
	metadata := baselineRelease
	if current != "" {
		metadata = release{}
		response, err := request(ctx, client, releaseAPI+"latest")
		if err != nil {
			return modelSet{}, err
		}
		defer response.Body.Close()
		if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&metadata); err != nil {
			return modelSet{}, err
		}
	}
	if !tagPattern.MatchString(metadata.Tag) {
		return modelSet{}, errors.New("the release is not compatible with Maia v1")
	}
	if current != "" && compareVersions(metadata.Tag, current) <= 0 {
		return modelSet{}, nil
	}
	if set, err := readModelSet(root, metadata.Tag); err == nil {
		return set, nil
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return modelSet{}, err
	}
	staging, err := os.MkdirTemp(root, ".download-")
	if err != nil {
		return modelSet{}, err
	}
	defer os.RemoveAll(staging)

	for level := 1100; level <= 1900; level += 100 {
		name := weightName(level)
		var size int64
		var digest string
		for _, asset := range metadata.Assets {
			if asset.Name == name {
				size, digest = asset.Size, asset.Digest
				break
			}
		}
		if size <= 0 || size > maxWeightSize {
			return modelSet{}, fmt.Errorf("the release has no compatible %s asset", name)
		}
		if err := downloadWeight(ctx, client, metadata.Tag, staging, name, size, digest); err != nil {
			return modelSet{}, fmt.Errorf("%s: %w", name, err)
		}
		if verify != nil {
			if err := verify(ctx, filepath.Join(staging, name)); err != nil {
				return modelSet{}, fmt.Errorf("%s failed the Lc0 check: %w", name, err)
			}
		}
	}
	if err := os.Rename(staging, filepath.Join(root, metadata.Tag)); err != nil {
		if set, readErr := readModelSet(root, metadata.Tag); readErr == nil {
			return set, nil
		}
		return modelSet{}, err
	}
	return readModelSet(root, metadata.Tag)
}

func downloadWeight(ctx context.Context, client *http.Client, tag, dir, name string, size int64, digest string) error {
	response, err := request(ctx, client, releaseDownload+tag+"/"+name)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	file, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(response.Body, size+1))
	closeErr := file.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return err
	}
	if n != size || (digest != "" && digest != fmt.Sprintf("sha256:%x", hash.Sum(nil))) {
		return errors.New("download integrity check failed")
	}
	return checkGzip(filepath.Join(dir, name))
}

func checkGzip(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer reader.Close()
	const maxDecoded = 64 << 20
	n, err := io.Copy(io.Discard, io.LimitReader(reader, maxDecoded+1))
	if err != nil {
		return err
	}
	if n == 0 || n > maxDecoded {
		return errors.New("unexpected decompressed weights size")
	}
	return nil
}

func latestInstalled(root string, base modelSet) modelSet {
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		tag := entry.Name()
		if !entry.IsDir() || !tagPattern.MatchString(tag) || compareVersions(tag, base.version) <= 0 {
			continue
		}
		if set, err := readModelSet(root, tag); err == nil {
			base = set
		}
	}
	return base
}
