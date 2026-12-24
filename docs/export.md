# export

`karl export` writes what karl holds as a ChatGPT data export: a
`conversations.json`, so that a program that reads one can read karl's
history.

ChatGPT's format is not published. this writes it as it is understood. a
reader written to the same understanding will agree with it, which says
nothing about whether ChatGPT would take the file.

## the command

    karl export [--of NAMES] [--session IDS] [--from WHEN] [--to WHEN]
                [--all] [--into FILE] [--dry-run] [--share N]

- with nothing chosen, every session but the subagents.
- `--of` takes agents by name, or session ids; `--session` takes ids. an
  id is the harness's, `platform:id`, 8 or more characters of its start,
  or karl's own key. both are comma-separated. one that karl does not
  have, or that fits several sessions, is an error.
- `--from` and `--to` keep the sessions with something said between them,
  and write each of those whole. a day, month or year is taken whole:
  `--to 2024-03` includes march.
- `--all` adds subagents, and theirs.
- `--into` makes a new file, and never writes over one. a run that fails
  takes its file away again. without it the export goes to standard output.
- `--dry-run` writes nothing and says what would be written.
- `--share` is how many cores it may use, in quarters.

it reads karl's database directly, so `database` must be set in the config,
and karl need not be running. it is written one session at a time, so the
whole need not fit in memory; one session does.

the counts are printed when it ends: on standard output with `--into` or
`--dry-run`, and otherwise on the error stream.

## what goes where

a session is a conversation, its id the platform's id of the session. a
subagent is a conversation of its own.

| karl | the export |
| --- | --- |
| the session's title | `title` |
| first and last times | `create_time`, `update_time` |
| events, in the session's order | a line of nodes under an empty root |
| a turn's words | a `text` message, each piece a part |
| thinking | a `thoughts` message, before the words |
| the turn's model | `metadata.model_slug` |
| harness, summary, meta and preserved turns | hidden from view |
| a subagent's turns | shown, in its own conversation |
| files and images | `metadata.attachments`: name, type, size |
| a tool call | the assistant's `code` message, `recipient` the tool |
| a result | the `tool`'s message, under its call |
| a failed result | a `system_error` message |

times are seconds since 1970 with six places, or null.

a message's id is made from karl's name for the event, and so are the ids
of the root and of everything else karl has no id for.

two exports of a session hold the same ids, so they can be joined. the
later holds all the earlier did, though a result that came in between them
may sit above what the earlier had right after its call.

## results and calls

the format ties a result to a call only by where it is: a result is the
child of its call. calls made together are answered one after another, so a
result is moved up to follow its call, and a second result of a call
follows the first, tied to nothing.

it is moved past what was said to the model while the tool ran, such as a
message queued mid-task, but never past anything the model said. words keep
their order, and everything keeps its time.

a result the model has spoken since stays where it is, under an empty node
if it would otherwise be under some other call.

## what has no place

left out, and counted:

- compaction boundaries (a summary that karl holds as a turn is written)
- findings, refusals and token counts
- records of directory, git branch, harness version or withdrawal
- agent names, and titles other than the present one
- tool call ids, exit codes and durations
- effort settings, and token counts of a turn
- the medium of a message, when it came other than by the harness
- a subagent's parent, and the session's platform, folder and project
- events karl holds and cannot read

written otherwise, and counted:

- a kind of turn the format does not have is a hidden message, and the
  kind of a shown one is whatever its role suggests
- a turn with no role is the user's, and hidden when it opens as a notice
  of the harness or a message from an agent does
- a turn with thinking and words is two messages
- a result's block that is not words is written as its JSON
- a cancelled result is a plain one
- a result of no call karl holds is under no tool's name

a session with nothing to write is left out and counted.

karl keeps a session as one history in the order it was written. where a
harness went back and tried again, both tries are in the line, and nothing
says which was kept.
