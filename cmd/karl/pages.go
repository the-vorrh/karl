package main

// The page each verb shows under its flags.

import "github.com/janearc/puzzlemouth/verb"

const findPage verb.Page = `# find

A line for each moment, with its date, who and a cite. With no words, the
latest of what --of, --from and --to mean. Put "quotes" round a phrase.

Searches of history are left out, and counted; --lookups takes them.`

const pullPage verb.Page = `# pull

CITE is a cite from a find, such as '#1f2e3a4b', a session id, or the
string a long answer ends with for its next part. Quote the '#'.`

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
