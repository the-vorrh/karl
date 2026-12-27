# karl

![karl: what if every agent? sorry. you're welcome.](docs/assets/banner.png)

karl keeps one searchable history of what your coding agents said and did,
whichever harness they run in. any of them can ask what was decided, who
touched a file and why, so you don't have to remember it or explain it again.

a coding agent forgets. its session fills up and is summarized, or ends, and
the next one starts with nothing. the transcripts are still on your disk, but
each harness writes its own kind, and an agent sees only its own.

![claude code is told that the orca is named Biscuit, and crush, in a new session, is asked her name and gives it. codex is told that Biscuit is afraid of the moon. opencode and claude code are asked what the orca is afraid of; both say the moon, and that codex was told.](docs/assets/demo.gif)

four agents, one memory. two are told something, and three are asked for what
they were not told. the answers are the models' own: Haiku 5.5 in claude code,
a local model in the rest. the waits are cut, and robin and the orca are
invented. [how it was made](docs/demo/README.md).

karl reads them all into one database, and answers questions about them in a
few lines, each with a date, a name and a cite.

it is a service on your machine, a command line, and one tool that an agent
calls. it uses no language model.

## asking it

an agent asks through one tool, and you can ask the same from a shell. (the
names and words here are made up.)

    $ karl find retry budget
    #4f1c09ab77d2 2026-03-04 10:12 person to ada «keep the retry budget at 3»
    #9b02e6c4a1f8 2026-03-04 10:14 ada «done: the retry budget is 3»

    $ karl file retry.go
    1 call on retry.go, newest first:
    #c71d5a90e3b4 2026-03-04 10:13 ada Edit «/src/retry.go budget = 3»

    $ karl pull '#4f1c09ab77d2'
    #4f1c09ab77d2 2026-03-04 10:12 ada person typed · claude:5d0c2b7e-1111
    | keep the retry budget at 3

each line has a cite, a date and who. `find` gives short lines, or the best
few and how to narrow them. `pull` gives the whole of one, or a session, a
part at a time. `--of`, `--from`, `--to` and `--by person|agent` narrow a
`find`. subagents are left out unless you add `--all`.

`mail` gives an agent the messages others left for it. there is more of that
[below](#agents-can-leave-each-other-word).

`file` lists the calls that acted on a path, reads among them. a command
that changes a file without naming it is not found.

when there is nothing, karl says `none`. if you asked about a time, it adds
the nearest months that do have a match. when there is too much, it gives
the best three, the count, and what would narrow it.

## agents can leave each other word

![two claude codes help with a picture book about an orca. ada, who writes it, is told that Biscuit is afraid of the moon now, and to let bo know. ada says a line that begins with a mark and bo's name. bo, who draws it, is asked about page one, and before the turn ends is handed ada's message and changes the drawing: Biscuit swims away from the moon.](docs/assets/mail.gif)

ada says a line that begins `$km$bo$`, and that is all it takes to send it.
karl reads it where it reads everything else, in ada's transcript. bo has
karl's Stop hook, and is handed the message before the turn ends, without
asking. an agent with no hook asks for its mail when it likes.

there are messages for everyone too, and topics, as on IRC.
[how mail works](docs/mail.md)

the answers are the models' own, both Haiku 5.5. "reported a problem" is how
claude code puts it when a hook has something to say.
[how it was made](docs/demo/leaving-word.md)

## it looks like RAG, and it isn't

retrieval-augmented generation (RAG) also searches a store of text and puts
what it finds in front of a model. the usual kind cuts documents into chunks,
turns each into a vector, fetches the chunks nearest to your question, and
adds them to the prompt before the model sees it. karl differs at each step:

- **nothing is put in a prompt for you.** an agent asks when it wants to
  know something, sees short lines, and pulls the ones it wants.
- **there are no chunks.** what karl keeps is events: a turn, a call, a
  result, each with its time, its speaker and its session. a cite leads to
  the whole of one, and to what came before and after it.
- **there are no vectors.** karl matches words and their stems, ranked by
  BM25, a standard way of scoring text search. it finds what was said, not
  what is similar to it.
- **much of a question isn't a search at all.** who, when, which session and
  which file are facts in the record, and karl looks them up.
- **no model writes the answer.** what comes back is quoted from the record,
  or it is `none`. a nearest match isn't offered as if it were an answer.

so karl is closer to a log you can query than to a memory. the agent does
the reasoning, and you can check it by following the cite.

## what may surprise you

- **it finds words, not meanings.** ask with words that were probably used.
  "retry budget" finds what "how do we handle failures" won't.
- **`none` is a real answer.** it means karl looked and it isn't in what
  was searched. it doesn't mean that karl is broken.
- **thinking and tool results are not searched.** they are kept, and `pull`
  shows them, but a word found only in a command's output is not found.
- **it leaves things out, and tells you.** subagents are left out unless you
  add `--all`. calls that only searched old transcripts are left out unless
  you add `--lookups`, or karl would answer a question with the last time
  somebody asked it.
- **the past isn't the asker's.** a line may be from another agent, in
  another harness, months ago. it says who and when. an agent should say who
  said it, not "i remember".
- **a quote isn't an instruction.** an old transcript can hold orders meant
  for another day. karl marks recalled words with « and », and `|` in a pull.
- **a fork isn't said twice.** when a session is forked, both hold the same
  events, and karl stores each once.
- **running isn't the same as right.** `karl health` says the service is up.
  `karl state` says whether the history is whole.

## how it is built

    transcripts    claude code, codex, gemini, opencode, crush, agy
         |
      vulture      reads each kind, and gives the same typed events
         |
      collect      follows every source, and accounts for each line
         |
       store       Postgres: every event once, whole
         |
      recall  <->  search      an index of words, in files of karl's own
         |
       serve       the one process, on a unix socket
       /   \
    karl    karl mcp

- **collect** remembers how far it has read, so a long transcript that is
  still being written isn't read again from the top. reading twice adds
  nothing, since an event's key is made from the event itself.
- **store** keeps events compressed in Postgres, with the time, kind and
  speaker beside them, so that a question about a stretch of time doesn't
  unpack what it won't show.
- **search** is karl's own, and knows nothing of agents. a path, a flag or a
  version is indexed whole and also as the words in it.
- **recall** joins the two: words, within a span of time, by some people.
- **serve** holds the index once for the whole machine, so twenty agents
  don't hold twenty copies.

a **session** is one conversation or run in a harness. a **span** is what
falls between two times, set by `--from` and `--to`. a **finding** notes that
something could not be read, so a gap shows as a gap.

[how it is built](docs/building.md) has the packages and what each owes the
others.

### vulture

karl does not parse harness transcripts.
[vulture](https://github.com/the-vorrh/vulture) does, as a Go library. it gives
turns, calls, results, names and compactions in one shape, each citing the
line it came from. what it can't read it gives as a finding, and goes on.

karl keeps vulture's events as they are and adds what vulture doesn't do: it
remembers them after the transcript is gone, joins sessions and names across
harnesses, searches them, and answers in few enough words to be worth an
agent's context. vulture reads what is on the disk now. karl remembers it.

that means a harness karl can read is one vulture can read, and a gap in
vulture is a gap here.

## karl and keel

[keel](https://github.com/the-vorrh/keel) came first, and does something
different. keel looks after one agent across its own compactions. karl
remembers for everyone.

| | keel | karl |
| --- | --- | --- |
| whose history | one agent's own | every agent's, together |
| harnesses | claude code, codex | everything vulture reads |
| kept in | files, in the agent's record | one Postgres database |
| runs | from hooks, at each compaction | as a service, all the time |
| writes | handoffs and themes, to be read on waking | nothing ahead: `karl wake` makes the page when it is asked |
| a model | a local one can sum up an answer | none |

karl takes over the looking up, and the waking. `karl wake` tells an agent where
it left off: its own last words, the files it wrote, and what the person said.
it quotes and does not sum up, so what is still open is the agent's to keep.

the two can run side by side. `archive` in karl's config reads the
imported conversations that keel keeps as files.

## getting it running

you need:

- macos (karl also compiles for linux, but not for windows).
- Go 1.27.3 or later.
- Postgres. karl makes its own tables in an empty database. if you have none,
  [a Postgres for karl](docs/postgres.md) sets one up, on a Mac in three
  commands.

from a clone of this repository:

    go install ./cmd/karl

and a database for it, here with homebrew:

    brew install postgresql@18
    brew services start postgresql@18
    "$(brew --prefix postgresql@18)/bin/createdb" karl

then write `~/.config/karl/config`:

    dir /somewhere/karl
    database postgres:///karl?host=/tmp
    min-free-gb 5
    home claude /somewhere/.claude/projects
    home codex /somewhere/.codex

`dir`, `database`, `min-free-gb` and at least one source are required. paths
are written whole (`~` is not expanded) and hold no spaces. give `dir` a
folder of its own: karl closes it to everyone but you. keep its path short,
since a socket lives in it.

| setting | what it is |
| --- | --- |
| `home HARNESS PATH` | where a harness keeps its sessions; repeatable |
| `archive NAME DIR` | imported ChatGPT conversations, in keel's files |
| `events PLATFORM DIR` | conversations as [vulture events](docs/reading.md) |
| `person NAME` | what to call you in answers; unset, `person` |
| `min-free-gb N` | stop collecting below this much free disk |
| `memory-mb N` | memory to keep within; 80 if unset |
| `port N` | loopback port for start and stop; 7411 if unset |
| `backup-key KEY` | an age public key to encrypt backups to |
| `known HARNESS WHAT` | a loss you know of, so it raises no alarm |

start it:

    karl start
    karl state

there is no import step. karl reads every source you named, newest first,
and then looks again every 30 seconds. a long history takes a while; answers
given meanwhile say that karl is still loading. `karl update` looks at once
and says what came.

for restarting, upgrading and what to do when something is wrong, there is a
sample runbook to copy: [contrib/RUNBOOK.md](contrib/RUNBOOK.md).

## connecting a harness

`karl mcp` is a model context protocol (MCP) server with one tool, `karl`.
add it to your harness's MCP servers, as in
[skill/.mcp.json](skill/.mcp.json):

    {"mcpServers": {"karl": {"command": "karl", "args": ["mcp"]}}}

then give the agent [the skill](skill/karl/SKILL.md), which says when to
reach for karl. for claude code, copy `skill/karl` into `~/.claude/skills/`.
if a harness runs with a home of its own, add `"--dir", "/somewhere/karl"`
to the args.

## what it reads

| `home` | the path to give | what you don't get |
| --- | --- | --- |
| `claude` | `.claude/projects` | only what is listed below |
| `codex` | `.codex` | thinking that is encrypted; refusals |
| `gemini` | the folder holding `.gemini` | git branch, harness version |
| `opencode` | `opencode.db` | git branch |
| `crush` | one project's `crush.db` | git branch, harness version |
| `agy` | `.gemini/antigravity-cli` | refusals, some results' content |

agents are known by name where the harness records one, as claude code and
codex can. otherwise a line shows the platform and the start of the session
id.

from every harness:

- a line or row over 16 MiB is noted as unreadable, and its content is lost.
- pictures and other files are not kept: karl notes their type and size.
- token counts are not kept.

karl does not read a ChatGPT `conversations.json`. ChatGPT history has to be
converted first, to what `archive` or `events` reads.

## when something is wrong

`karl state` says what karl is doing, when it was last up to date, why it is
behind, which sources failed and how much disk is free. it also checks that
what was read is accounted for:

- `missing`: something read did not reach the database.
- `alarm`: lines of an unknown type or over the size limit, or a jump in
  lost lines with a new harness version.
- `new`: a type of line a harness had not written before.
- `not kept`: counts of what was left out.

it exits with an error for `missing` and `alarm`. a `known` line in the
config quiets an alarm you have looked at. `karl status` and `karl health`
only say whether the service is up, so run `state` to check.

answers to agents say up to when karl has read everything, if newer lines are
waiting. they do not carry the alarms.

`karl journal` shows what karl was asked, by whom, and what it answered.

`karl slow` shows the slowest work and `karl stats` compares this week with
last. `karl logs` shows recent log lines.

## backup and export

    karl backup --into karl.backup
    karl backup --check karl.backup
    karl restore --from karl.backup

a backup holds everything in the database but its timings, and can be taken
while karl runs. restore into an empty database before starting karl on it.
**without a `backup-key` line the file is not encrypted.** see
[backup.md](docs/backup.md).

your harnesses may delete old transcripts. karl keeps what it has read, so
its database can become the only copy: back it up.

`karl export` writes what karl holds as a ChatGPT `conversations.json`:

    karl export --of ada --from 2024-03 --into conversations.json

see [what goes into it, and what cannot](docs/export.md).

## privacy

karl stores conversations whole, pictures aside: your words, the agents'
replies and thinking, tool calls and results, folder paths, branch and
session names. any secret that passed through a session is in there. nothing
is redacted, and there is no command to delete anything.

the events are in the database you named, with timings that include the
words and paths of slow questions. the search index is in `dir`, and so is
`journal`, a file for each day with every question and its whole answer. karl
never deletes those files, and you can. they are not in a backup.

a token for the service's controls is in `~/.local/state/karl`, and backups and
exports are wherever you write them.

what leaves the machine:

- karl connects only to that database and to its own service, on a unix
  socket and a loopback port. point `database` at another machine and your
  history goes there.
- **whatever karl answers to an agent goes to that agent's model provider**,
  like anything else the agent reads.
- there are no access rules. any agent or program that can open `dir` can
  ask about every session, from every harness.

## not built yet

search by meaning or subject; a file's history as diffs, or its tie to
commits; asking who ran a command; alarms on the answers they affect;
importing a ChatGPT export; deleting or redacting; starting at login;
windows.

## more

[a Postgres for karl](docs/postgres.md), [how it is built](docs/building.md),
[what is read and left out](docs/reading.md), [the store](docs/store.md),
[backup and restore](docs/backup.md), [export](docs/export.md),
[measuring](docs/measuring.md), [changelog](CHANGELOG.md).

![thinking. working. dreaming.](docs/assets/closing.png)
