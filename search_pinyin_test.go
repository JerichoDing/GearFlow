package main

import (
	"strings"
	"testing"
)

// The oracle expands only short fixtures, independently of the production
// graph matcher, then compares the best ordinary string match for each query.
func expandedPronunciations(parts [][]string) []string {
	result := []string{""}
	for _, part := range parts {
		var next []string
		for _, prefix := range result {
			for _, choice := range part {
				next = append(next, prefix+choice)
			}
		}
		result = next
	}
	return result
}

func TestPinyinPatternMatchesShortPronunciationOracle(t *testing.T) {
	full, initials, ok := newPinyinPatterns("重行乐")
	if !ok {
		t.Fatal("short polyphonic fixture did not produce pinyin")
	}
	for name, pattern := range map[string]pinyinPattern{
		"full polyphonic": full,
		"initials":        initials,
		"exclusive readings": {
			parts:   [][]string{{"ab", "ca"}, {"b", "ac"}, {"ab", "c"}},
			longest: 6,
		},
	} {
		t.Run(name, func(t *testing.T) {
			pronunciations := expandedPronunciations(pattern.parts)
			queries := map[string]bool{"zzzz": true, "notapronunciation": true}
			for _, pronunciation := range pronunciations {
				// Every exact, prefix and substring, including across syllables.
				for start := 0; start < len(pronunciation); start++ {
					for end := start + 1; end <= len(pronunciation); end++ {
						queries[pronunciation[start:end]] = true
					}
				}
				var alternating strings.Builder
				for i := 0; i < len(pronunciation); i += 2 {
					alternating.WriteByte(pronunciation[i])
				}
				queries[alternating.String()] = true
			}
			// Exhaust short queries to catch an illegal mixture of two
			// alternative readings from the same character.
			var addQueries func(string, int)
			addQueries = func(prefix string, remaining int) {
				if prefix != "" {
					queries[prefix] = true
				}
				if remaining == 0 {
					return
				}
				for _, r := range "abc" {
					addQueries(prefix+string(r), remaining-1)
				}
			}
			addQueries("", 5)
			for query := range queries {
				want := -1
				for _, pronunciation := range pronunciations {
					if candidate := rank(pronunciation, query); candidate >= 0 && (want < 0 || candidate < want) {
						want = candidate
					}
				}
				if got := pattern.rank(query); got != want {
					t.Fatalf("query %q: graph rank %d, expanded-pronunciation rank %d", query, got, want)
				}
			}
		})
	}
}

func TestPinyinLongPolyphonicNameKeepsAllReadingsWithoutExpansion(t *testing.T) {
	const repetitions = 48
	full, initials, ok := newPinyinPatterns(strings.Repeat("重行乐", repetitions))
	if !ok {
		t.Fatal("long polyphonic fixture did not produce pinyin")
	}
	for name, pattern := range map[string]pinyinPattern{"full": full, "initials": initials} {
		t.Run(name, func(t *testing.T) {
			if len(pattern.parts) != repetitions*3 {
				t.Fatal("each character should have one compact alternatives node")
			}
			var lastReading strings.Builder
			for _, choices := range pattern.parts {
				if len(choices) == 0 {
					t.Fatal("empty pronunciation node")
				}
				lastReading.WriteString(choices[len(choices)-1])
			}
			if got := pattern.rank(lastReading.String()); got != 0 {
				t.Fatalf("last reading combination was truncated: rank=%d", got)
			}
		})
	}
}

func TestPinyinMixedUnicodeDoesNotCombineUnrelatedCharacterBytes(t *testing.T) {
	full, _, _ := newPinyinPatterns("工具éª")
	if got := full.rank("ê"); got != -1 {
		t.Fatalf("combined bytes from separate Unicode characters: rank=%d", got)
	}
	if got := full.rank("gongjuéª"); got != 0 {
		t.Fatalf("lost mixed Unicode name: rank=%d", got)
	}
}
