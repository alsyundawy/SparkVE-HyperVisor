// Package netapply — read-only configuration diff & dry-run safety validator (NW-01).
package netapply

import (
	"errors"
	"strings"
)

// DiffResult summarizes read-only added and removed lines between current and proposed configs.
type DiffResult struct {
	Changed bool     `json:"changed"`
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
}

// ComputeLineDiff produces a bounded non-destructive diff between current and proposed text.
func ComputeLineDiff(current, proposed string) (DiffResult, error) {
	if len(current) > 256*1024 || len(proposed) > 256*1024 {
		return DiffResult{}, errors.New("network config exceeds 256 KiB limit")
	}
	if strings.ContainsRune(proposed, '\x00') {
		return DiffResult{}, errors.New("null byte forbidden in proposed network config")
	}
	curSet := make(map[string]int)
	for _, line := range strings.Split(current, "\n") {
		trim := strings.TrimRight(line, "\r")
		curSet[trim]++
	}
	propSet := make(map[string]int)
	for _, line := range strings.Split(proposed, "\n") {
		trim := strings.TrimRight(line, "\r")
		propSet[trim]++
	}
	added := make([]string, 0)
	for _, line := range strings.Split(proposed, "\n") {
		trim := strings.TrimRight(line, "\r")
		if trim == "" {
			continue
		}
		if curSet[trim] == 0 {
			added = append(added, trim)
		} else {
			curSet[trim]--
		}
	}
	removed := make([]string, 0)
	for _, line := range strings.Split(current, "\n") {
		trim := strings.TrimRight(line, "\r")
		if trim == "" {
			continue
		}
		if propSet[trim] == 0 {
			removed = append(removed, trim)
		} else {
			propSet[trim]--
		}
	}
	return DiffResult{
		Changed: len(added) > 0 || len(removed) > 0,
		Added:   added,
		Removed: removed,
	}, nil
}
