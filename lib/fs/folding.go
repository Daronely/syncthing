// Copyright (C) 2017 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package fs

import (
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// UnicodeLowercaseNormalized returns the Unicode case folded variant of s,
// having also normalized it to normalization form C.
func UnicodeLowercaseNormalized(s string) string {
	if isASCII, isLower := isASCII(s); isASCII {
		if isLower {
			return s
		}
		return toLowerASCII(s)
	}

	return foldUnicode(s)
}

func isASCII(s string) (bool, bool) {
	isLower := true
	for _, b := range []byte(s) {
		if b > unicode.MaxASCII {
			return false, isLower
		}
		if 'A' <= b && b <= 'Z' {
			isLower = false
		}
	}
	return true, isLower
}

func toLowerASCII(s string) string {
	var (
		b   strings.Builder
		pos int
	)
	b.Grow(len(s))
	for i, c := range []byte(s) {
		if c < 'A' || 'Z' < c {
			continue
		}
		if pos < i {
			b.WriteString(s[pos:i])
		}
		pos = i + 1
		b.WriteByte(c + 'a' - 'A')
	}
	if pos != len(s) {
		b.WriteString(s[pos:])
	}
	return b.String()
}

func foldUnicode(s string) string {
	// Compose first, so that canonically equivalent inputs (e.g. NFC "\u0130"
	// and NFD "I\u0307") fold to the same result.
	s = norm.NFC.String(s)
	// Full case folding, like the case insensitive filesystems we try to
	// match (f2fs with the casefold option, which follows the Unicode
	// CaseFolding.txt "full" mappings): a rune can fold to more than one
	// rune, e.g. U+0130 (LATIN CAPITAL LETTER I WITH DOT ABOVE) folds to
	// "i" plus U+0307 (COMBINING DOT ABOVE), not just "i". The result is
	// left as is — re-composing it would undo the fold.
	return cases.Fold().String(s)
}
