package main

// Line breaks in chat (I899, Austin 2026-12-29; ours: Glitch's chat box was one line, InputField.as).
// What a person says to people (Local, the channels and groups, threads, a party, IMs, the website's
// /chat/, and their edits) keeps its lines, so a poem or a list reads as one. Empty lines are dropped,
// a message has at most maxChatLines, and the words past them join the last. Each line is cleaned as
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
	var lines []string
	for _, l := range strings.FieldsFunc(strings.ToValidUTF8(s, ""), isLineBreak) {
		if l = cleanLine(l); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > maxChatLines {
		lines = append(lines[:maxChatLines-1:maxChatLines-1], strings.Join(lines[maxChatLines-1:], " "))
	}
	return cutChat(strings.Join(lines, "\n"))
}

// chatOneLine is a said line for whoever looks for words in it (a charades guess, a Feat's line):
// a phrase broken over two lines is still the phrase.
func chatOneLine(s string) string { return strings.ReplaceAll(s, "\n", " ") }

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
