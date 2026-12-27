// Package mail reads the messages that agents leave for each other in what
// they say. Nothing is sent: a message is a line of a transcript, and karl,
// which reads them all, is asked for those to a name.
//
//	$km$ada$the retry budget is 5 now, see config/retry.go
//	$km$all$main is frozen until the release is out
//	$km$retries$the last three are green
//
// A message begins a line, with the mark, a name and a dollar sign, and goes
// on to the next blank line, message or fence.
//
// As on IRC, the name is an agent's, all, or a topic, which anything can be.
// A topic is made by being written to, and whoever writes to one is on it.
// With no words, a sender goes on a topic and says nothing, and with a dash
// before its name leaves:
//
//	$km$retries$
//	$km$-retries$
//
// Much that holds a mark is no message: a quotation, a page about this, an
// answer read back. So a mark within a line is none, nor one in fenced code,
// and karl never shows the mark when it gives a message, so that repeating
// what it said sends nothing.
package mail

import (
	"strings"
	"unicode"
)

const (
	// Mark begins a message.
	Mark = "$km$"
	// Everyone is the name that means every agent.
	Everyone = "all"
	// Word is what a search for the mark looks for.
	Word = "km"
	// nameMost is the longest name, in bytes. A session's id fits.
	nameMost = 64
)

// Letter is one message, or a sender going on or off a topic.
type Letter struct {
	// To is the name as written, without a # or a dash before it.
	To string
	// Text is what it says, its lines kept, or empty for nothing.
	Text string
	// Leaves says the sender leaves the topic.
	Leaves bool
}

// Agent reads the messages in what an agent said.
func Agent(text string) []Letter {
	var got []Letter
	// open is the message that a line goes on with, or -1.
	open, fence := -1, ""
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if mark := fenced(line, fence); mark != "" {
			open = -1
			if fence != "" {
				mark = ""
			}
			fence = mark
			continue
		}
		one, ok := addressed(line)
		switch {
		case fence != "":
		case ok:
			got, open = append(got, one), len(got)
		case strings.TrimSpace(line) == "":
			open = -1
		case open >= 0:
			got[open].Text += "\n" + line
		}
	}
	for i := range got {
		got[i].Text = strings.TrimSpace(got[i].Text)
	}
	return got
}

// Person reads the messages in what a person typed. People paste, and what
// they paste may hold a mark, so theirs has to begin with one.
func Person(text string) []Letter {
	text = strings.TrimSpace(text)
	if _, ok := addressed(text); !ok {
		return nil
	}
	return Agent(text)
}

// addressed reads the line that begins a message.
func addressed(line string) (Letter, bool) {
	line, ok := strings.CutPrefix(line, Mark)
	if !ok {
		return Letter{}, false
	}
	to, text, ok := strings.Cut(line, "$")
	to, leaves := strings.CutPrefix(to, "-")
	to = strings.TrimPrefix(to, "#")
	return Letter{To: to, Text: text, Leaves: leaves}, ok && Named(to)
}

// Named reports whether a word can be a name.
func Named(word string) bool {
	return word != "" && len(word) <= nameMost &&
		!strings.ContainsFunc(word, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) &&
				!strings.ContainsRune("-_.:/", r)
		})
}

// fenced is the fence a line is, or empty. Within a fence only its own kind,
// as long or longer and with nothing after it, ends it.
func fenced(line, within string) string {
	line = strings.TrimSpace(line)
	for _, mark := range []string{"`", "~"} {
		rest := strings.TrimLeft(line, mark)
		run := line[:len(line)-len(rest)]
		switch {
		case len(run) < len("```"):
		case within == "":
			return run
		case strings.HasPrefix(run, within) && rest == "":
			return run
		}
	}
	return ""
}
