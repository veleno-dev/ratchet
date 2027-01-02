package lang

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"slices"

	"github.com/veleno-dev/ratchet/internal/model"
)

const (
	minCloneBlockTokens = 10
	minCloneWindowStmts = 5
	maxCloneWindowStmts = 16
)

type stmtTokenSpan struct {
	line    int
	endLine int
	tokens  []string
}

type cloneBlock struct {
	file    string
	line    int
	endLine int
	tokens  []string
}

func appendCloneSpans(filePath string, bodyStart, bodyEnd int, spans []stmtTokenSpan, out *[]cloneBlock) {
	if len(spans) == 0 {
		return
	}
	var allTokens []string
	for _, sp := range spans {
		allTokens = append(allTokens, sp.tokens...)
	}
	if len(allTokens) >= minCloneBlockTokens {
		*out = append(*out, cloneBlock{file: filePath, line: bodyStart, endLine: bodyEnd, tokens: allTokens})
	}
	if len(spans) < minCloneWindowStmts {
		return
	}
	maxWin := min(len(spans), maxCloneWindowStmts)
	for start := 0; start <= len(spans)-minCloneWindowStmts; start++ {
		var windowTokens []string
		limit := min(start+maxWin, len(spans))
		for end := start; end < limit; end++ {
			windowTokens = append(windowTokens, spans[end].tokens...)
			if end-start+1 < minCloneWindowStmts || len(windowTokens) < minCloneBlockTokens || (start == 0 && end == len(spans)-1) {
				continue
			}
			*out = append(*out, cloneBlock{file: filePath, line: spans[start].line, endLine: spans[end].endLine, tokens: slices.Clone(windowTokens)})
		}
	}
}

type cloneMatch struct {
	hash  uint64
	fileA string
	fileB string
	a     cloneBlock
	b     cloneBlock
}

func hashCloneTokens(lang model.Lang, tokens []string) uint64 {
	hasher := fnv.New64a()
	_, _ = hasher.Write([]byte(lang))
	_, _ = hasher.Write([]byte{0})
	for _, tok := range tokens {
		_, _ = hasher.Write([]byte(tok))
		_, _ = hasher.Write([]byte{0})
	}
	return hasher.Sum64()
}

// DetectClones finds structurally identical token blocks across files and non-overlapping duplicates within a file.
func DetectClones(results []Result, minTokens int) []model.QualityFinding {
	if minTokens <= 0 {
		return nil
	}
	buckets := map[uint64][]cloneBlock{}
	for _, res := range results {
		for _, block := range res.cloneBlocks {
			if len(block.tokens) < minTokens {
				continue
			}
			h := hashCloneTokens(res.Lang, block.tokens)
			buckets[h] = append(buckets[h], block)
		}
	}
	matches := collectCloneMatches(buckets)
	accepted := dedupeCloneMatches(matches)
	if len(accepted) == 0 {
		return nil
	}
	findings := make([]model.QualityFinding, 0, len(accepted))
	for _, m := range accepted {
		fix := "Extract shared helper instead of duplicating structural logic across files."
		key := fmt.Sprintf("%016x:%s", m.hash, m.fileB)
		if m.fileA == m.fileB {
			fix = "Extract a local helper or lookup map instead of repeating structural blocks in the same file."
			key = fmt.Sprintf("%016x:%s:intra", m.hash, m.fileB)
		}
		lines := blockEnd(m.b) - m.b.line + 1
		findings = append(findings, model.QualityFinding{
			Rule:    "ast-clone",
			Key:     key,
			Target:  m.fileB,
			File:    m.fileB,
			Line:    m.b.line,
			Message: fmt.Sprintf("%s:%d: structural AST clone (%s) matches %s:%d", m.b.file, m.b.line, formatCloneLines(lines), m.a.file, m.a.line),
			Fix:     fix,
		})
	}
	slices.SortFunc(findings, func(a, b model.QualityFinding) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Key, b.Key))
	})
	return findings
}

func collectCloneMatches(buckets map[uint64][]cloneBlock) []cloneMatch {
	var matches []cloneMatch
	for h, group := range buckets {
		if len(group) < 2 {
			continue
		}
		sortCloneBlocks(group)
		canonical := group[0]
		matchedByFile := map[string][]cloneBlock{canonical.file: {canonical}}
		for i := 1; i < len(group); i++ {
			cand := group[i]
			if blockOverlapsAny(cand, matchedByFile[cand.file]) {
				continue
			}
			matchedByFile[cand.file] = append(matchedByFile[cand.file], cand)
			matches = append(matches, cloneMatch{hash: h, fileA: canonical.file, fileB: cand.file, a: canonical, b: cand})
		}
	}
	return matches
}

func sortCloneBlocks(group []cloneBlock) {
	slices.SortFunc(group, func(a, b cloneBlock) int {
		return cmp.Or(cmp.Compare(a.file, b.file), cmp.Compare(a.line, b.line), cmp.Compare(a.endLine, b.endLine))
	})
}

func dedupeCloneMatches(matches []cloneMatch) []cloneMatch {
	slices.SortFunc(matches, func(a, b cloneMatch) int {
		return cmp.Or(
			cmp.Compare(len(b.b.tokens), len(a.b.tokens)),
			cmp.Compare(blockEnd(b.b)-b.b.line, blockEnd(a.b)-a.b.line),
			cmp.Compare(a.fileA, b.fileA),
			cmp.Compare(a.fileB, b.fileB),
			cmp.Compare(a.a.line, b.a.line),
			cmp.Compare(a.b.line, b.b.line),
			cmp.Compare(a.hash, b.hash),
		)
	})

	acceptedByFile := map[string][]cloneBlock{}
	var result []cloneMatch
	for _, candidate := range matches {
		if blockOverlapsAny(candidate.b, acceptedByFile[candidate.fileB]) {
			continue
		}
		acceptedByFile[candidate.fileB] = append(acceptedByFile[candidate.fileB], candidate.b)
		result = append(result, candidate)
	}
	return result
}

func blockOverlapsAny(candidate cloneBlock, existing []cloneBlock) bool {
	for _, prev := range existing {
		if candidate.line <= blockEnd(prev) && prev.line <= blockEnd(candidate) {
			return true
		}
	}
	return false
}

func blockEnd(b cloneBlock) int {
	if b.endLine < b.line {
		return b.line
	}
	return b.endLine
}

func formatCloneLines(n int) string {
	if n == 1 {
		return "1 line"
	}
	return fmt.Sprintf("%d lines", n)
}
