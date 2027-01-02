package lang

import (
	"crypto/sha256"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"sync"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

const maxParseCacheEntries = 4096

type cachedGoAST struct {
	fset    *token.FileSet
	file    *ast.File
	imports []string
	err     error
}

type cachedTreeFile struct {
	fact     model.FileFact
	funcs    []model.FuncMetric
	clones   []cloneBlock
	findings []model.QualityFinding
}

type boundedCache[V any] struct {
	mu      sync.RWMutex
	entries map[[32]byte]V
}

func (c *boundedCache[V]) get(key [32]byte) (V, bool) {
	c.mu.RLock()
	val, ok := c.entries[key]
	c.mu.RUnlock()
	return val, ok
}

func (c *boundedCache[V]) put(key [32]byte, val V) {
	c.mu.Lock()
	if c.entries == nil || len(c.entries) >= maxParseCacheEntries {
		c.entries = make(map[[32]byte]V, 256)
	}
	c.entries[key] = val
	c.mu.Unlock()
}

var (
	goASTCache    boundedCache[cachedGoAST]
	treeFileCache boundedCache[cachedTreeFile]
)

func hashParts(parts ...[]byte) [32]byte {
	h := sha256.New()
	for i, part := range parts {
		if i > 0 {
			_, _ = h.Write([]byte{0})
		}
		_, _ = h.Write(part)
	}
	var sum [32]byte
	h.Sum(sum[:0])
	return sum
}

func parseGoFileCached(filePath string, data []byte) (*token.FileSet, *ast.File, []string, error) {
	key := hashParts([]byte(filePath), data)
	if hit, ok := goASTCache.get(key); ok {
		return hit.fset, hit.file, hit.imports, hit.err
	}
	fset := token.NewFileSet()
	af, err := parser.ParseFile(fset, filePath, data, 0)
	var imps []string
	if err == nil {
		imps = make([]string, 0, len(af.Imports))
		for _, imp := range af.Imports {
			imps = append(imps, strings.Trim(imp.Path.Value, `"`))
		}
	}
	goASTCache.put(key, cachedGoAST{fset: fset, file: af, imports: imps, err: err})
	return fset, af, imps, err
}

func analyzeTreeFileCached(a treeAnalyzer, sf model.SourceFile, cfg config.Config, res *Result) {
	rawCfg, _ := json.Marshal(cfg.Quality)
	key := hashParts([]byte(a.spec.Lang), []byte(sf.Path), rawCfg, sf.Data)
	if hit, ok := treeFileCache.get(key); ok {
		appendTreeFileResult(res, hit)
		return
	}
	var single Result
	a.analyzeFile(sf, cfg, &single)
	if len(single.Files) == 0 {
		return
	}
	entry := cachedTreeFile{
		fact:     single.Files[0],
		funcs:    single.Funcs,
		clones:   single.cloneBlocks,
		findings: single.QualityFindings,
	}
	treeFileCache.put(key, entry)
	appendTreeFileResult(res, entry)
}

func appendTreeFileResult(res *Result, entry cachedTreeFile) {
	res.Files = append(res.Files, entry.fact)
	res.Funcs = append(res.Funcs, entry.funcs...)
	res.cloneBlocks = append(res.cloneBlocks, entry.clones...)
	res.QualityFindings = append(res.QualityFindings, entry.findings...)
}
