# reading

`sessions`, `archive` and `lines` read a platform and give `stream.Source`s.
they give vulture's events as vulture made them. what they add is in `stream`:
the key, the time, the position. what they leave out is listed here, and
nowhere else is anything left out.

## sessions: live harnesses, through vulture

- a turn is given when it has words, thinking or an attachment. one with
  none of these only marks a call or a result, which have events.
- calls, results, boundaries and refusals are all given, whole. there is no
  limit on a result.
- media inside a result's content, as base64, is replaced by its type and
  size. it is the one change made to an event, and it is made on a copy.
- a finding is given, since it is how a gap shows. a torn last line, and a
  summary not yet written, are only noted: the next reading may have them.
- a record is given when its working directory, git branch or harness
  version differs from the last one given, and when it was withdrawn. it is
  how a relative path is understood later. the others are not given.
- a name is given when it changes what stands. a codex rollout can repeat
  the names of the thread it came from: those are not this session's. of a
  nickname and a role on one line, the nickname is the name.
- a message queued mid-task and delivered is given as a turn with its words
  and no role or kind, since vulture does not say who sent it.
- not given: preserved copies, whose originals are there, and usage.

### reading on

a claude code or codex transcript of 4 MiB or more, written to within the
last 7 days, is read from where the last read stopped: `Source.ReadOn`.
smaller ones, older ones, and compressed rollouts are read whole and keep
nothing.

an older one that is written to again is read whole once, and read on from
then. karl drops the state and index of a file 7 days after its last
writing, at the end of a pass.

- what is saved is the byte and line reached after the last whole line, a
  hash of the 4 KiB before it, what karl carries between lines, and which
  earlier lines stand for what vulture carries.
- claude code: the first line, the first to name a version, the first
  compaction, and one still waiting for its summary. an index finds lines
  by message uuid, tool call id and the time of a turn.
- codex: the `session_meta` a rollout opens with, the last `turn_context`,
  the first turn, reasoning no turn has taken, calls with no result and
  their runs, and an open compaction. the index finds calls by id. one that
  does not open so is read whole.
- vulture cannot start part way. it is handed those lines, the ones the new
  part looks up (the call a result answers, the messages a compaction keeps,
  the turns a copy may repeat), and then the new part. the cites are put
  back to the lines of the file, and what the old lines give is dropped.
- each line read back is checked to be the one indexed. if one is not, or
  the file is shorter or the hashed stretch differs, it is read whole.
- the items are those a whole read would give, with the same keys and
  positions. tests hold it to that over made sessions cut anywhere.
- a torn last line is given, as a whole read gives it, and not counted as
  read.
- the saved state names its revision and the vulture it was made with. a
  change to either drops it. a test fails when `go.mod` moves vulture, so
  that what its reader looks up is looked over before the name is changed.
- the first read of a large transcript is a whole one, and holds what
  vulture holds for one.

## archive: conversations kept as files

- platform `chatgpt`. a person's words are a typed turn of the user, the
  model's a plain turn of the assistant.
- who the agent was is a `Name` event of the agent kind, at the start.
- vulture has no harness for it, so `About.format` is left unset.
- the cite is the session's id and the line in the file read.

## lines: conversations kept as events

a folder with a `.jsonl` file for each conversation. other files are passed
over. the first line is `{"session": …}`, vulture's `Session` as protojson,
and each line after it `{"event": …}`, one `Event`. other fields on a line
are the writer's, and are passed over. the config names the platform:

    events chatgpt /somewhere/conversations

- every event is given, of every branch, in the order of the file, records
  and findings among them. turns that were hidden or put in are turns like
  any other.
- an event with no time has its record's, or else the last before it.
- each source is whole, stamped from its file's bytes, read a line at a
  time. a line may be any length.
- a line that cannot be read fails that conversation, named by file and
  line, and what was stored of it stays. a first line that is not a session
  keeps the file out, and it is said.
- a session's key is `platform:id`, as the archive's is, so a conversation
  given this way takes the place of the same one from an archive. do not
  give the same conversations both ways: each change to one would put it
  over the other.
- two files of one conversation are one: the later folder's is read, and
  the other is said.

## all of them

- the same original read twice gives the same keys, and so does a fork's
  copy of history, on a platform that shows it is one.
- `Item.Time` is the event's own time, or that of the record it is on.
- the event's cite names the session in `About.id`.

### what a key is made of

a key is made so that reading an event again, or from a copy of its
session, gives the same one, and the event is stored once.

`archive` makes a turn's key from the conversation, when it was said, by
whom and the words, and a count among turns that are otherwise alike.

`lines` makes it from the platform, the conversation, the id of the message
cited, which case of event it is and its place among those of that case on
that message.

what the event says is not in it: a newer export, or a better reading, may
say a message otherwise, and it takes the old one's place. an event that
cites no message is named by what it is, apart from its line.

`sessions` makes it from the platform, which case of event it is, its place
among those of that case on one record, its call id, the record, and a
digest of these fields and no others:

| event | fields |
| --- | --- |
| turn | texts, thinking |
| call | tool, input |
| result | content, before media is replaced |
| name | kind, text |
| refusal | code |
| finding | kind, field |
| record | cwd, git branch, version, withdrawn |
| boundary | none: its record is enough |

the list is short so that a field vulture fills later renames nothing.
changing the list, or what names a record, stores all history again.

the record is:

- claude code: its uuid alone, so a fork's copy has the same key. a line
  with no uuid is named by session, line and time.
- codex: the session, the item id or else the line, and the time.
- the others: the session and the record's id, or else line and time.

two are named otherwise. a gemini result can move to a later message, so it
is named by the call it answers, whatever it says. a message delivered
mid-turn is named by when it left the queue and its words.

### what is not met

- a line or row over vulture's 16 MiB cap arrives as a finding, not as the
  event it held.
- a data url inside longer text stays in a result, as does base64 with no
  media type beside it.
- a database reply read half written has other words once finished, so the
  half one is kept beside the finished one.

## what became of each unit

every source keeps an account: its units (lines, rows or messages), as karl
counts them itself, and one thing that became of each.

- `kept`, `left` (events, all left out), `bare` (only a record), `unknown`,
  `over-cap`, `malformed`, `blank`, `unaccounted`. media taken from a result
  is counted beside these.
- with them: types by name, and events given to the store, held by the
  session, and new to it. counts and names only, never what was said.

a fault is an account that does not add up: a unit unaccounted, the sum not
the count, an event given and not held, or more stored than given. a part
read on adds to the copy's account; a whole read replaces it.

a source being written as its rows were counted says so, and is not held to
the sum until a later read.

## sentinels

after a whole pass that stored something, karl looks over the accounts, and
`karl state` lists what it finds, exiting 1 for the first two.

- `missing`: a fault.
- `alarm`: units of an unknown type, or over the line cap, or a share of
  unknown, over-cap or malformed units that jumps in one harness version.
- `new`: a type a harness had not written before. what the first whole pass
  saw is taken for the start, and said of nothing.
- `not kept`: counts of what is accounted for and not kept, by type: bare,
  unknown, over-cap, malformed, `left` (read and left out, `left copy` for
  a message in two copies of a conversation) and media of results. only
  unknown, over-cap and jumps alarm.

a `known` line in the config says the person knows of it: `known claude
pr-link`, `known codex over-cap`, `known claude jump:unknown`. a unit that
claims no type is `(untyped)`.

accounts are kept as marks, so a backup carries them. a source read before
accounts were kept has none until it is read again, and a fault of a file
since deleted stays.
