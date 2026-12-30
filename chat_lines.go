package main

// Line breaks in chat (I899, Austin 2026-12-29; ours: Glitch's chat box was one line, InputField.as).
// What a person says to people (Local, the channels and groups, threads, a party, IMs, the website's
// /chat/, and their edits) keeps its lines, so a poem or a list reads as one. One empty line between two
// paragraphs stays (Austin 2026-12-30; several are one, and it is not one of the eight), a message has at
// most maxChatLines with words, and the words past them join the last. Each line is cleaned as
// one always was (cleanChat), and maxChat counts the breaks too. Names, notes and orders stay one line.
//
// The game's js/chat-lines.js and the site's ChatHistory::cleanLines hold the same rule. A page or a
// site from before this shows a break as a space.

import (
	"strings"
	"unicode/utf8"
)

const maxChatLines = 8

func isLineBreak(r rune) bool {
	return (r >= '\n' && r <= '\r') || r == 0x85 || r == 0x2028 || r == 0x2029
}

// cleanChatLines is cleanChat with the line breaks kept.
func cleanChatLines(s string) string {
	var out strings.Builder
	n, gap := 0, false
	s = strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\r\n", "\n")
	for s != "" {
		l := s
		if i := strings.IndexFunc(s, isLineBreak); i < 0 {
			s = ""
		} else {
			_, w := utf8.DecodeRuneInString(s[i:])
			l, s = s[:i], s[i+w:]
		}
		if l = cleanLine(l); l == "" {
			gap = true
			continue
		}
		switch {
		case n == 0:
		case n >= maxChatLines:
			out.WriteByte(' ')
		case gap:
			out.WriteString("\n\n")
		default:
			out.WriteByte('\n')
		}
		out.WriteString(l)
		n, gap = n+1, false
	}
	return cutChat(out.String())
}

// chatOneLine is a said line for whoever looks for words in it (a charades guess, a Feat's line):
// a phrase broken over two lines is still the phrase.
func chatOneLine(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\n\n", "\n"), "\n", " ")
}

// cutChat keeps the first maxChat characters. A message cut there loses a link to an item or a place it
// cut in half (chatLinkWrap), so none ends in half a link.
func cutChat(s string) string {
	if utf8.RuneCountInString(s) <= maxChat {
		return s
	}
	s = string([]rune(s)[:maxChat])
	if strings.Count(s, chatLinkWrap)%2 != 0 {
		s = s[:strings.LastIndex(s, chatLinkWrap)]
	}
	return strings.TrimRight(s, " \n")
}
