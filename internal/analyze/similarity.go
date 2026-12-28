package analyze

import (
	"fmt"
	"hash/fnv"
	"math"
	"sort"
	"strings"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/source"
)

const (
	maxLCSLines = 1500
)

type normalizedFile struct {
	path       string
	lineHashes []uint64
	unique     []uint64
	counts     map[uint64]int
}

func detectNearDuplicates(files []model.SourceFile, cfg config.Config) []model.QualityFinding {
	minLines := cfg.Quality.NearDupMinLines
	minPct := cfg.Quality.NearDupPct
	if minLines <= 0 || minPct <= 0 {
		return nil
	}

	docs := collectNormalizedFiles(files, minLines)
	if len(docs) < 2 {
		return nil
	}
	sort.Slice(docs, func(i, j int) bool {
		return docs[i].path < docs[j].path
	})

	pairs := candidateDuplicatePairs(docs)
	var findings []model.QualityFinding
	for _, pair := range pairs {
		left, right := docs[pair[0]], docs[pair[1]]
		if ratioPct(lengthUpperBound(len(left.lineHashes), len(right.lineHashes))) < minPct {
			continue
		}
		// Multiset Dice is an exact upper bound for normalized-line LCS Dice.
		upper := multisetDiceCounts(left.counts, right.counts, len(left.lineHashes)+len(right.lineHashes))
		if ratioPct(upper) < minPct {
			continue
		}
		ratio := upper
		if len(left.lineHashes) <= maxLCSLines && len(right.lineHashes) <= maxLCSLines {
			ratio = lineSimilarity(left.lineHashes, right.lineHashes)
		}
		pct := ratioPct(ratio)
		if pct < minPct {
			continue
		}
		findings = append(findings, model.QualityFinding{
			Rule:    "near-duplicate",
			Key:     left.path + "<->" + right.path,
			Target:  right.path,
			File:    right.path,
			Message: fmt.Sprintf("%s is %d%% similar to %s", right.path, pct, left.path),
			Fix:     fmt.Sprintf("Extract shared logic between %s and %s into one reusable file or helper.", left.path, right.path),
		})
	}
	sort.Slice(findings, func(i, j int) bool {
		return findings[i].Key < findings[j].Key
	})
	return findings
}

func collectNormalizedFiles(files []model.SourceFile, minLines int) []normalizedFile {
	var docs []normalizedFile
	for _, file := range files {
		if _, ok := source.DetectLang(file.Path); !ok {
			continue
		}
		if source.IsTestFile(file.Path) || source.IsGenerated(file.Path, file.Data) {
			continue
		}
		doc, ok := normalizeSourceFile(file, minLines)
		if ok {
			docs = append(docs, doc)
		}
	}
	return docs
}

func normalizeSourceFile(file model.SourceFile, minLines int) (normalizedFile, bool) {
	rawLines := strings.Split(string(file.Data), "\n")
	var hashes []uint64
	counts := map[uint64]int{}

	for _, rawLine := range rawLines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		hash := hashLine(trimmed)
		hashes = append(hashes, hash)
		counts[hash]++
	}
	if len(hashes) < minLines {
		return normalizedFile{}, false
	}
	unique := make([]uint64, 0, len(counts))
	for hash := range counts {
		unique = append(unique, hash)
	}
	return normalizedFile{
		path:       file.Path,
		lineHashes: hashes,
		unique:     unique,
		counts:     counts,
	}, true
}

func hashLine(line string) uint64 {
	hasher := fnv.New64a()
	_, _ = hasher.Write([]byte(line))
	return hasher.Sum64()
}

func candidateDuplicatePairs(docs []normalizedFile) [][2]int {
	index := map[uint64][]int{}
	for idx, doc := range docs {
		for _, hash := range doc.unique {
			index[hash] = append(index[hash], idx)
		}
	}
	// Skip lines appearing in >50% of large repos only; small repos must never drop 3-way copies.
	maxDocFreq := len(docs)
	if len(docs) >= 20 {
		maxDocFreq = len(docs) / 2
	}

	seen := map[[2]int]bool{}
	var pairs [][2]int
	for _, postings := range index {
		if len(postings) < 2 || len(postings) > maxDocFreq {
			continue
		}
		pairs = appendPostingPairs(pairs, seen, postings)
	}
	return pairs
}

func appendPostingPairs(pairs [][2]int, seen map[[2]int]bool, postings []int) [][2]int {
	for i := 0; i < len(postings); i++ {
		for j := i + 1; j < len(postings); j++ {
			left, right := postings[i], postings[j]
			if left > right {
				left, right = right, left
			}
			pair := [2]int{left, right}
			if !seen[pair] {
				seen[pair] = true
				pairs = append(pairs, pair)
			}
		}
	}
	return pairs
}

func lengthUpperBound(leftLen, rightLen int) float64 {
	total := leftLen + rightLen
	if total == 0 {
		return 0
	}
	return float64(2*minInt(leftLen, rightLen)) / float64(total)
}

func multisetDiceCounts(left, right map[uint64]int, total int) float64 {
	if total == 0 {
		return 0
	}
	if len(left) > len(right) {
		left, right = right, left
	}
	shared := 0
	for hash, leftCount := range left {
		if rightCount := right[hash]; rightCount > 0 {
			shared += minInt(leftCount, rightCount)
		}
	}
	return float64(2*shared) / float64(total)
}

func lineSimilarity(left, right []uint64) float64 {
	total := len(left) + len(right)
	if total == 0 {
		return 0
	}
	if len(left) < len(right) {
		left, right = right, left
	}
	prev := make([]int, len(right)+1)
	cur := make([]int, len(right)+1)
	for _, leftHash := range left {
		for j, rightHash := range right {
			if leftHash == rightHash {
				cur[j+1] = prev[j] + 1
			} else if prev[j+1] >= cur[j] {
				cur[j+1] = prev[j+1]
			} else {
				cur[j+1] = cur[j]
			}
		}
		prev, cur = cur, prev
		clear(cur)
	}
	return float64(2*prev[len(right)]) / float64(total)
}

func ratioPct(ratio float64) int {
	return int(math.Floor(ratio*100 + 1e-9))
}
