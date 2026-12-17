package identity

import (
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DERPMapCache persists the DERP map that tailcat fetches between helper
// processes. Each URL gets a derpmap-<escaped-url>.json file whose mtime is the
// stored-at time, plus a parallel .etag file. tailcat treats a map younger than
// an hour as fresh, so helper launches in that window need no network fetch.
// It implements [tailcat.DERPMapCache].
type DERPMapCache struct {
	// Dir overrides the cache directory. Empty means <user cache dir>/tailcraft.
	Dir string
}

func (c DERPMapCache) paths(fetchURL string) (dataPath, etagPath string, err error) {
	dir := c.Dir
	if dir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return "", "", err
		}
		dir = filepath.Join(base, "tailcraft")
	}
	base := filepath.Join(dir, "derpmap-"+url.QueryEscape(fetchURL))
	return base + ".json", base + ".etag", nil
}

func (c DERPMapCache) Get(fetchURL string) (data []byte, etag string, storedAt time.Time, ok bool) {
	dataPath, etagPath, err := c.paths(fetchURL)
	if err != nil {
		return nil, "", time.Time{}, false
	}
	info, err := os.Stat(dataPath)
	if err != nil {
		return nil, "", time.Time{}, false
	}
	data, err = os.ReadFile(dataPath)
	if err != nil {
		return nil, "", time.Time{}, false
	}
	if b, err := os.ReadFile(etagPath); err == nil {
		etag = strings.TrimSpace(string(b))
	}
	return data, etag, info.ModTime(), true
}

func (c DERPMapCache) Put(fetchURL string, data []byte, etag string) error {
	dataPath, etagPath, err := c.paths(fetchURL)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dataPath), 0o700); err != nil {
		return err
	}
	if err := writeAtomic(dataPath, data); err != nil {
		return err
	}
	if etag == "" {
		if err := os.Remove(etagPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return writeAtomic(etagPath, []byte(etag))
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".derpmap-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
