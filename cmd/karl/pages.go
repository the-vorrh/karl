package main

// The page each verb shows under its flags.

import "github.com/the-vorrh/puzzlemouth/verb"

const findPage verb.Page = `# find

A line for each moment, with its date, who and a cite. With no words, the
latest of what --of, --from and --to mean; with --from, how that time went, a
line for each stretch of talk. Put "quotes" round a phrase.

Searches of history are left out, and counted; --lookups takes them.`

const pullPage verb.Page = `# pull

CITE is a cite from a find, such as '#1f2e3a4b', a session id, or the
string a long answer ends with for its next part. Quote the '#'.

--topic 1 gives the talk a cite is part of, as far as it stays on its
subject, and says why it stops where it does. --topic 2 goes further.`

const filePage verb.Page = `# file

The calls that named PATH, newest first. A shorter path finds longer ones
that end with it.`

const statePage verb.Page = `# state

What karl is doing, how far behind it is, what it could not read, and how
much room there is. The service's own status is 'karl status'.`

const slowPage verb.Page = `# slow

The slow answers and passes, and the slowest of each operation in each
hour, each with its stages, what it went through and what was asked.`

const statsPage verb.Page = `# stats

Each operation: how often, the middle time and the slow end, this week
beside last, and how much karl held at the end of each. --stages has the
parts of each as well.`

const journalPage verb.Page = `# journal

The last questions karl was asked, oldest first: when, by whom, what they
asked, how much they were given and how long it took. --answers has each
answer whole. What karl said of itself, as a trouble that came or went, is
there too, in its place.

It is read from the files in the folder journal, in karl's own, one for each
day, so it needs no karl running. Nothing is taken out of them.`

const mcpPage verb.Page = `# mcp

An MCP server on standard input and output with one tool, karl. A harness
starts it. Give --dir where the harness has a home of its own.`

const exportPage verb.Page = `# export

What karl holds, as a ChatGPT conversations.json: a conversation a session,
written whole. --of takes agents or session ids, and --session ids: the
harness's, platform:id, 8 or more of its start, or a key. --from and --to
keep the sessions with something said between them. --all adds subagents.
It reads karl's database, and needs no karl running.

What the format has no place for is counted and said. With no --into the
export goes to standard output and the counts to the error stream.`

const updatePage verb.Page = `# update

Has karl look now rather than at its next pass, waits until what it finds is
stored and can be searched, and says what came and what failed.`

const wakePage verb.Page = `# wake

Where the last session in --home left off: the agent's last words, the files
it wrote and what the person said to it, in under 9,000 characters. karl
reads what is new first, and says so when it cannot; --dry-run does not.

An agent that moved is given its homes, the present one first, parted by
commas: --home /new/ada,/old/ada.

--hook is for a SessionStart hook, of Claude Code or Codex. Codex files its
transcripts by day, so there the hook needs --home. It tells of the same session
after a compaction, of the one before at a start or a clear, and says nothing
on a resume. It always ends well, and says on the page what went wrong.`

const mailPage verb.Page = `# mail

The messages agents left for NAME in what they said, oldest first, each with a
cite. A message is a line that begins with a mark and a name, which is an
agent's, all, or a topic:

    $km$ada$the retry budget is 5 now, see config/retry.go

An agent is on the topics it has written to, and a line with no words after the
name puts it on one. NAME can be a topic too, for what was said on it.

By itself this looks at the last day, or at --from and --to, and leaves the mail
unread. --take gives what is new since NAME last asked, and counts it as read,
as an agent's own asking does. NAME can be a session's id, and in Claude Code it
can be left out.

--hook is for a Stop hook, of Claude Code. When there is new mail it has the
agent read it before it stops, once a turn. It says nothing when there is none
or karl is not running.`
