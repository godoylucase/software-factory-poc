package stats

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
)

// CacheFile is the file of the cache in Options.CacheDir.
const CacheFile = "cache.json"

// cacheVersion is the version of the format of CacheFile: a cache of another
// version is ignored and written again.
const cacheVersion = 1

// cacheFile is CacheFile: the measurement of the Runs with their pull request
// merged, by the id of their Run Summary comment.
type cacheFile struct {
	Version int                  `json:"version"`
	Runs    map[string]cachedRun `json:"runs"`
}

// cachedRun is what the measurement of a Run with its pull request merged
// reads from GitHub and git, which no longer changes: the rest it reads from
// the Run Summary in every measurement.
type cachedRun struct {
	// UpdatedAt is the updated_at of the Run Summary comment that was
	// measured: another one measures the Run again.
	UpdatedAt string `json:"updated_at"`
	PR        int    `json:"pr"`
	// OwnCommits are the Interventions of the own commits of the pull
	// request.
	OwnCommits []cachedIntervention `json:"own_commits"`
}

type cachedIntervention struct {
	What string `json:"what"`
	Kind string `json:"kind"`
}

// cache is the cache of the measurement in a folder. A cache without a folder
// keeps nothing.
type cache struct {
	dir      string
	runs     map[string]cachedRun
	changed  bool
	warnings io.Writer
}

// loadCache reads the cache of dir. A cache that cannot be read, of another
// version or broken is empty, with a warning in warnings.
func loadCache(dir string, warnings io.Writer) *cache {
	c := &cache{dir: dir, runs: map[string]cachedRun{}, warnings: warnings}
	if dir == "" {
		return c
	}
	path := filepath.Join(dir, CacheFile)
	data, err := os.ReadFile(path) //nolint:gosec // the folder of the cache is chosen by whoever runs the measurement
	if errors.Is(err, fs.ErrNotExist) {
		return c
	}
	if err != nil {
		c.warn("no se pudo leer la caché %s, así que se mide todo desde GitHub (%v)", path, err)
		return c
	}
	var f cacheFile
	if err := json.Unmarshal(data, &f); err != nil {
		c.warn("la caché %s está rota, así que se mide todo desde GitHub (%v)", path, err)
		return c
	}
	if f.Version != cacheVersion {
		c.warn("la caché %s es de otra versión (%d, no %d), así que se mide todo desde GitHub", path, f.Version, cacheVersion)
		return c
	}
	if f.Runs != nil {
		c.runs = f.Runs
	}
	return c
}

// get returns the pull request and the own commits of the Run of the comment
// cm, if the cache has them for its updated_at.
func (c *cache) get(cm Comment) (int, []intervention, bool) {
	if c.dir == "" || cm.ID == 0 {
		return 0, nil, false
	}
	r, ok := c.runs[cacheKey(cm)]
	if !ok || r.UpdatedAt != cm.UpdatedAt {
		return 0, nil, false
	}
	own := make([]intervention, len(r.OwnCommits))
	for i, in := range r.OwnCommits {
		own[i] = intervention{what: in.What, kind: in.Kind}
	}
	return r.PR, own, true
}

// put keeps the pull request pr and the own commits own of the Run of the
// comment cm.
func (c *cache) put(cm Comment, pr int, own []intervention) {
	if c.dir == "" || cm.ID == 0 {
		return
	}
	r := cachedRun{UpdatedAt: cm.UpdatedAt, PR: pr, OwnCommits: make([]cachedIntervention, len(own))}
	for i, in := range own {
		r.OwnCommits[i] = cachedIntervention{What: in.what, Kind: in.kind}
	}
	c.runs[cacheKey(cm)] = r
	c.changed = true
}

// forget drops the Run of the comment cm, measured again without keeping it.
func (c *cache) forget(cm Comment) {
	if c.dir == "" || cm.ID == 0 {
		return
	}
	key := cacheKey(cm)
	if _, ok := c.runs[key]; ok {
		delete(c.runs, key)
		c.changed = true
	}
}

// save writes the cache in its folder, if it changed. A cache that cannot be
// written is a warning.
func (c *cache) save() {
	if c.dir == "" || !c.changed {
		return
	}
	data, err := json.Marshal(cacheFile{Version: cacheVersion, Runs: c.runs})
	if err == nil {
		err = writeCacheFile(c.dir, data)
	}
	if err != nil {
		c.warn("no se pudo guardar la caché en %s (%v)", c.dir, err)
	}
}

func (c *cache) warn(format string, args ...any) {
	if c.warnings == nil {
		return
	}
	_, _ = fmt.Fprintf(c.warnings, "factory-stats: "+format+"\n", args...)
}

// cacheKey is the key of the Run of the comment cm in the cache: the id of
// the comment.
func cacheKey(cm Comment) string {
	return strconv.FormatInt(cm.ID, 10)
}

// writeCacheFile writes data as the CacheFile of dir, replacing it whole, so
// a measurement that is cut does not leave it half written.
func writeCacheFile(dir string, data []byte) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, CacheFile+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, CacheFile))
}
