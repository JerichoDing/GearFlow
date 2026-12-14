package main

import (
	"slices"
	"strings"
	"unicode"

	"github.com/mozillazg/go-pinyin"
)

// Each character keeps its possible readings. Matching this small graph avoids
// generating exponentially many strings or dropping readings at an arbitrary cap.
type pinyinPattern struct {
	parts   [][]string
	longest int
}

func compactPinyin(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' || r == '\'' || r == '’' {
			return -1
		}
		return r
	}, text)
}

func newPinyinPatterns(text string) (full, initials pinyinPattern, converted bool) {
	args := pinyin.NewArgs()
	args.Heteronym = true
	appendPart := func(pattern *pinyinPattern, choices []string) {
		part := make([]string, 0, len(choices))
		longest := 0
		for _, choice := range choices {
			if choice != "" && !slices.Contains(part, choice) {
				part = append(part, choice)
				longest = max(longest, len(choice))
			}
		}
		pattern.parts = append(pattern.parts, part)
		pattern.longest += longest
	}
	for _, r := range compactPinyin(text) {
		var readings []string
		if unicode.Is(unicode.Han, r) {
			readings = pinyin.SinglePinyin(r, args)
		}
		if len(readings) == 0 {
			appendPart(&full, []string{string(r)})
			appendPart(&initials, []string{string(r)})
			continue
		}
		converted = true
		appendPart(&full, readings)
		var letters []string
		for _, reading := range readings {
			if reading != "" {
				letters = append(letters, string([]rune(reading)[0]))
			}
		}
		appendPart(&initials, letters)
	}
	return
}

func (pattern pinyinPattern) rank(q string) int {
	if q == "" || len(q) > pattern.longest {
		return -1
	}
	// Prefix/exact matching: positions record how far a valid pronunciation
	// has consumed the query after each character, without mixing readings.
	positions := make([]bool, len(q)+1)
	positions[0] = true
	prefix := false
	for i, choices := range pattern.parts {
		next := make([]bool, len(q)+1)
		for pos, possible := range positions {
			if !possible || pos == len(q) {
				continue
			}
			for _, syllable := range choices {
				rest := q[pos:]
				if strings.HasPrefix(syllable, rest) {
					if len(syllable) == len(rest) && i == len(pattern.parts)-1 {
						return 0
					}
					prefix = true
				} else if strings.HasPrefix(rest, syllable) {
					next[pos+len(syllable)] = true
				}
			}
		}
		positions = next
	}
	if prefix {
		return 1
	}
	// KMP states let a substring start in any reading, including mid-syllable.
	failure := make([]int, len(q))
	for i, j := 1, 0; i < len(q); i++ {
		for j > 0 && q[i] != q[j] {
			j = failure[j-1]
		}
		if q[i] == q[j] {
			j++
		}
		failure[i] = j
	}
	positions = make([]bool, len(q))
	positions[0] = true
	for _, choices := range pattern.parts {
		next := make([]bool, len(q))
		for pos, possible := range positions {
			if !possible {
				continue
			}
			for _, syllable := range choices {
				matched := pos
				for i := 0; i < len(syllable); i++ {
					for matched > 0 && syllable[i] != q[matched] {
						matched = failure[matched-1]
					}
					if syllable[i] == q[matched] {
						matched++
					}
					if matched == len(q) {
						return 3
					}
				}
				next[matched] = true
			}
		}
		positions = next
	}
	// For subsequences, the furthest matched position dominates shorter ones.
	queryRunes := []rune(q)
	matched := 0
	for _, choices := range pattern.parts {
		best := matched
		for _, syllable := range choices {
			pos := matched
			for _, r := range syllable {
				if pos == len(queryRunes) {
					break
				}
				if r == queryRunes[pos] {
					pos++
				}
			}
			best = max(best, pos)
		}
		matched = best
		if matched == len(queryRunes) {
			return 4
		}
	}
	return -1
}
