package run

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/render"
)

const replayCacheSchema = "v1"

type commitSnapshot struct {
	ProdLOC   int            `json:"prod_loc"`
	Dirs      int            `json:"dirs"`
	MaxCmdLOC int            `json:"max_cmd_loc"`
	BigFiles  int            `json:"big_files"`
	GodTypes  int            `json:"god_types"`
	TestOnly  int            `json:"test_only"`
	Parallels int            `json:"parallels"`
	Unwired   int            `json:"unwired"`
	Errors    int            `json:"errors"`
	FrozenLOC int            `json:"frozen_loc"`
	FileLOC   map[string]int `json:"file_loc"`
}

type diffSnapshot struct {
	Added   int               `json:"added"`
	Deleted int               `json:"deleted"`
	ByFile  map[string][2]int `json:"by_file,omitempty"`
}

type replayDiskCache struct {
	dir string
}

func openReplayCache(cfg config.Config) *replayDiskCache {
	if os.Getenv("RATCHET_NO_CACHE") != "" {
		return nil
	}
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		return nil
	}
	dir := filepath.Join(base, "ratchet", "replay-"+replayCacheSchema, hashReplayConfig(cfg))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil
	}
	return &replayDiskCache{dir: dir}
}

func hashReplayConfig(cfg config.Config) string {
	raw, _ := json.Marshal(cfg)
	h := sha256.New()
	_, _ = h.Write([]byte(replayCacheSchema))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(Version))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(raw)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func (c *replayDiskCache) loadSnapshot(sha string) (commitSnapshot, bool) {
	if c == nil {
		return commitSnapshot{}, false
	}
	var snap commitSnapshot
	if !readCacheJSON(filepath.Join(c.dir, "commit-"+sha+".json"), &snap) {
		return commitSnapshot{}, false
	}
	return snap, true
}

func (c *replayDiskCache) saveSnapshot(sha string, snap commitSnapshot) {
	if c == nil {
		return
	}
	writeCacheJSON(c.dir, filepath.Join(c.dir, "commit-"+sha+".json"), snap)
}

func (c *replayDiskCache) loadDiff(fromSHA, toSHA string) (diffSnapshot, bool) {
	if c == nil {
		return diffSnapshot{}, false
	}
	var diff diffSnapshot
	name := "diff-" + fromSHA + "-" + toSHA + ".json"
	if !readCacheJSON(filepath.Join(c.dir, name), &diff) {
		return diffSnapshot{}, false
	}
	return diff, true
}

func (c *replayDiskCache) saveDiff(fromSHA, toSHA string, diff diffSnapshot) {
	if c == nil {
		return
	}
	name := "diff-" + fromSHA + "-" + toSHA + ".json"
	writeCacheJSON(c.dir, filepath.Join(c.dir, name), diff)
}

func readCacheJSON(path string, dst any) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return json.Unmarshal(raw, dst) == nil
}

func writeCacheJSON(dir, target string, val any) {
	raw, err := json.Marshal(val)
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
	}
}

func snapshotFromReport(rep model.Report, cfg config.Config) commitSnapshot {
	_, maxCmd := rep.MaxCmdBin()
	viols := analyze.ScanViolations(rep, cfg)
	fileLOC := make(map[string]int, len(rep.FileLOC))
	for f, loc := range rep.FileLOC {
		fileLOC[f] = loc
	}
	frozen := 0
	for _, fr := range cfg.Freeze {
		frozen += rep.PrefixLOC(fr.Path)
	}
	return commitSnapshot{
		ProdLOC:   rep.ProdLOC,
		Dirs:      len(rep.AllDirs),
		MaxCmdLOC: maxCmd,
		BigFiles:  len(rep.BigFiles),
		GodTypes:  len(rep.GodTypes),
		TestOnly:  len(rep.TestOnlyTypes),
		Parallels: len(rep.Parallels),
		Unwired:   len(rep.UnwiredPkgs),
		Errors:    len(viols),
		FrozenLOC: frozen,
		FileLOC:   fileLOC,
	}
}

func applySnapshotToPoint(pt *render.ReplayPoint, snap commitSnapshot) {
	pt.ProdLOC = snap.ProdLOC
	pt.Dirs = snap.Dirs
	pt.MaxCmdLOC = snap.MaxCmdLOC
	pt.BigFiles = snap.BigFiles
	pt.GodTypes = snap.GodTypes
	pt.TestOnly = snap.TestOnly
	pt.Parallels = snap.Parallels
	pt.Unwired = snap.Unwired
	pt.Errors = snap.Errors
	pt.FrozenLOC = snap.FrozenLOC
	pt.FileLOC = snap.FileLOC
}

func selectReplayIndices(total, step int) []int {
	var selected []int
	for i := 0; i < total; i++ {
		if i != 0 && i != total-1 && i%step != 0 {
			continue
		}
		selected = append(selected, i)
	}
	return selected
}

func replayWorkers(jobs int) int {
	if jobs <= 1 {
		return 1
	}
	workers := min(runtime.GOMAXPROCS(0), 8)
	if workers < 1 {
		workers = 1
	}
	return min(jobs, workers)
}

func runParallel(count int, fn func(i int) error) error {
	if count == 0 {
		return nil
	}
	jobs := make(chan int, count)
	for i := 0; i < count; i++ {
		jobs <- i
	}
	close(jobs)
	errs := make([]error, count)
	var failed atomic.Bool
	var wg sync.WaitGroup
	for w := 0; w < replayWorkers(count); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			drainParallelJobs(jobs, errs, &failed, fn)
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func drainParallelJobs(jobs <-chan int, errs []error, failed *atomic.Bool, fn func(int) error) {
	for idx := range jobs {
		if failed.Load() {
			return
		}
		if err := fn(idx); err != nil {
			errs[idx] = err
			failed.Store(true)
			return
		}
	}
}
