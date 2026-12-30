# changelog

## v0.0.5

- a typed read-only identify operation over the socket: `POST /identify`
  and `Client.Identify(ctx, asked)` return the sessions a session key or
  id can mean by calling karl's existing `Store.Identify`.
- it reads no events, opens no database and writes no history.
  `store.Identity` now carries json tags; whomst and narrow readers use it
- updated runbook

## v0.0.4

- karl lives at `github.com/the-vorrh/karl` now, and that is its module path.
  v0.0.3 and earlier keep the old path, and GitHub forwards it
- it is built on vulture v0.2.2 and puzzlemouth v0.1.9, from the same new home.
  after this upgrade karl reads a session that is still being written from its
  start, once. a long history is not read again
- karl mail: agents can leave each other messages in what they say. a line
  that begins `$km$ada$` is for ada, and `$km$all$` is for everyone. any other
  name is a topic, for those who write to it, as on IRC
- `karl mail`, or the tool's `mail`, gives an agent each message once. nothing
  is sent: karl reads the transcripts it already reads.
  [how it works](docs/mail.md)
- `karl mail --hook` is for a Stop hook in claude code. an agent with new mail
  reads it before its turn ends
- a second demo in the readme: one agent leaves word for another.
  [how it was made](docs/demo/leaving-word.md)
- a karl started again just after it stopped could be told that karl was
  already running. it lets go of its folder at once now
- when karl started a program just as it let go of its index, the next look at
  what was new could leave the index unsaved until the one after. it saves now
- `karl backup` and `karl restore` keep to their `--share`. they used a fifth
  more than they were told, for collecting garbage, which nothing counted

## v0.0.3

- [a Postgres for karl](docs/postgres.md) says how to set one up, from nothing:
  with homebrew, or one of karl's own that is not on the network. the readme
  used to say only that you need one
- `contrib/up.sh` starts karl's Postgres and then karl, whichever is down
- when Postgres is up but has no database for karl, or won't let it in, karl
  says so. it used to say to start Postgres

## v0.0.2

- messages that vulture v0.2.0 took for copies are no longer lost: after a
  compaction, a second message of the same sender, time and length was left
  out though it said something else. this needs vulture v0.2.1
- karl reads every session once more after this upgrade, to find what was left
  out. it takes a while on a long history, and adds only what was missing
- `karl wake` tells an agent where it left off: its own last words, the files
  it wrote and what the person said to it, quoted and not summed up. `--hook`
  is for a SessionStart hook, in claude code or codex. `--home NEW,OLD` is for
  an agent that has moved
- `karl pull CITE --topic 1` gives the talk a cite is part of, as far as it
  stays on its subject, and says why it stops at each end. `--topic 2` and
  more go wider. the tool that agents call has `topic` too
- the `karl` tool tells a harness that it only reads and stays on this
  machine, so a harness that asks about each call has less reason to
- asked only for a time, as `karl find --from 2024-03-05`, karl tells how it
  went: up to 12 stretches of talk in order, each with how much was said and
  how to read it. it used to give a busy morning as one line
- `karl journal` shows what karl was asked, by whom, and what it answered,
  word for word with `--answers`. troubles are there too. it is a file for
  each day in `journal`, in karl's folder, and needs no karl running
- a demo in the readme, with the tapes and scripts that make it in `docs/demo`
- `contrib/RUNBOOK.md` is a sample runbook: starting, restarting, upgrading,
  backing up, and what to do when something is wrong
- when conversations are going on, an answer says up to when karl has read
  everything, not that it is behind, and says nothing when the time asked for
  is before that
- `game build signed` builds karl and signs it with the ssh key git signs
  with, for `karl --who` to check

## v0.0.1

- the first release: one searchable history of claude code, codex, gemini,
  opencode, crush and agy sessions, kept in Postgres
- `find`, `pull` and `file` ask it, from a shell or through one MCP tool.
  every answer is quoted from the record, with a date, a name and a cite
- `state` says how far behind karl is, and whether anything read did not
  reach the database
- `backup` and `restore`, and `export` as a ChatGPT `conversations.json`
