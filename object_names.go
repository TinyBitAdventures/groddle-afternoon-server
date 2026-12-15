package main

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Unified NFC Unicode naming rule for all in-world Name Me! / renameable objects (Report #1320 /
// I487, Option A): street/home animals, Quarter/Treehouse shared pets, and Cubimals.
// Matches spike/public/js/object-names.js and groddle-afternoon-site/src/PetCat.php.
// Player character names and group names stay ASCII and are NOT handled here.

// objectNameRune is a character kept in an object name: Unicode letters (\p{L}), Unicode numbers
// (\p{N}), ASCII space, and punctuation ' - . , ! ? ¡ ¿.
func objectNameRune(r rune) bool {
	if unicode.IsLetter(r) || unicode.IsNumber(r) {
		return true
	}
	switch r {
	case ' ', '\'', '-', '.', ',', '!', '?', '\u00A1', '\u00BF':
		return true
	}
	return false
}

// objectNameOK reports whether s contains at least one Unicode letter or number ([\p{L}\p{N}]).
func objectNameOK(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return true
		}
	}
	return false
}

// sanitizeObjectName cleans user-submitted Name Me! text: curly apostrophes (U+2018, U+2019) to
// straight ', whitespace collapsed to a single ASCII space, non-allowed runes dropped, trimmed,
// and capped at max Unicode code points. Does not run filterWords.
func sanitizeObjectName(raw string, max int) string {
	var b strings.Builder
	inSpace := true // skips leading spaces
	for _, r := range raw {
		if r == utf8.RuneError {
			continue
		}
		if r == '\u2018' || r == '\u2019' {
			r = '\''
		}
		if unicode.IsSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		if objectNameRune(r) {
			b.WriteRune(r)
			inSpace = false
		}
	}
	out := strings.Trim(b.String(), " ")
	if max <= 0 {
		return ""
	}
	if utf8.RuneCountInString(out) > max {
		out = strings.Trim(string([]rune(out)[:max]), " ")
	}
	return out
}

// validObjectName validates a wire/stored object name strictly (no control chars, no unsupported
// symbols, at most max Unicode code points, at least one Unicode letter or number). Curly
// apostrophes are straightened, leading/trailing ASCII spaces trimmed, and repeated ASCII spaces
// collapsed. Returns "" when invalid.
func validObjectName(raw string, max int) string {
	if !utf8.ValidString(raw) || max <= 0 {
		return ""
	}
	s := strings.Trim(raw, " ")
	if s == "" {
		return ""
	}
	var b strings.Builder
	prevSpace := false
	runes := 0
	hasAlnum := false
	for _, r := range s {
		if r == '\u2018' || r == '\u2019' {
			r = '\''
		}
		if r == ' ' {
			if prevSpace {
				continue
			}
			prevSpace = true
		} else {
			if !objectNameRune(r) {
				return ""
			}
			prevSpace = false
			if unicode.IsLetter(r) || unicode.IsNumber(r) {
				hasAlnum = true
			}
		}
		runes++
		if runes > max {
			return ""
		}
		b.WriteRune(r)
	}
	if !hasAlnum {
		return ""
	}
	return b.String()
}

// sanitizeCopyObjectName keeps objectNameRune plus word-filter grawlix symbols (so filtered Cubimal
// names survive trades/drops/mail idempotently), collapses whitespace, trims, caps at max Unicode
// code points, runs filterWords, and requires at least one Unicode letter/number or '#'.
func sanitizeCopyObjectName(raw string, max int) string {
	if max <= 0 {
		return ""
	}
	var b strings.Builder
	inSpace := true
	for _, r := range raw {
		if r == utf8.RuneError {
			continue
		}
		if r == '\u2018' || r == '\u2019' {
			r = '\''
		}
		if unicode.IsSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		if objectNameRune(r) || (r < 0x80 && strings.IndexByte(wordFilterSymbols, byte(r)) >= 0) {
			b.WriteRune(r)
			inSpace = false
		}
	}
	out := strings.Trim(b.String(), " ")
	if utf8.RuneCountInString(out) > max {
		out = strings.Trim(string([]rune(out)[:max]), " ")
	}
	out = strings.Trim(filterWords(out), " ")
	if !objectNameOK(out) && !strings.ContainsRune(out, '#') {
		return ""
	}
	return out
}
