package domain

import "regexp"

// knockermixTag matches #knockermix (or #knockermixes) as a standalone
// hashtag. The leading guard keeps URL fragments like example.com/#knockermix
// from counting. Migration 8 backfills with an equivalent Postgres regex.
var knockermixTag = regexp.MustCompile(`(?i)(?:^|[^\w/])#knockermix(?:es)?\b`)

// HasKnockermixTag reports whether a Discord message marks its links as mixes
// made by one of the crew.
func HasKnockermixTag(content string) bool {
	return knockermixTag.MatchString(content)
}
