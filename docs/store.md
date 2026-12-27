# the store

karl keeps vulture's events, in Postgres, as vulture gives them. it adds a
key, a place and a medium, which are in package `stream`. it translates
nothing, so a field vulture adds later is kept without a change here.

## contract

    Open(ctx, url string) (*Store, error)        // makes its own tables
    (*Store) Close()
    (*Store) Release()           // drops the connections, and their memory
    (*Store) Put(ctx, stream.Session, []stream.Item) (added int, err error)
    (*Store) Replace(ctx, stream.Session, []stream.Item) error
    (*Store) ReplaceFrom(ctx, stream.Session,
        iter.Seq2[stream.Item, error]) error
    (*Store) Get(ctx, ids []int64) ([]Stored, error)       // in ids' order
    (*Store) After(ctx, id int64, limit int, kinds ...stream.Kind)
        ([]Stored, error)                        // no kinds: every kind
    (*Store) Generation(ctx) (int64, error)
    (*Store) Refs(ctx, prefix string, limit int) ([]Stored, error)
    (*Store) Around(ctx, id int64, events int) ([]Stored, error)
    (*Store) Cited(ctx, *cite.Ref) ([]Stored, error)
    (*Store) Span(ctx, stream.Span, limit int) ([]Stored, error)
    (*Store) Among(ctx, ids []int64, stream.Span)
        (kept []int64, tally Tally, err error)   // in ids' order
    (*Store) Latest(ctx, stream.Span, limit int) ([]Stored, Tally, error)
    (*Store) Nearest(ctx, time.Time, stream.Span)
        (before, after *Stored, err error)
    (*Store) Names(ctx) ([]Named, error)
    (*Store) Standing(ctx) ([]Standing, error)   // every session's row
    (*Store) Housed(ctx, project string) ([]Housed, error)  // latest first
    (*Store) Holdings(ctx, sessions []int64) (map[int64][]int64, error)
    (*Store) Mark(ctx, source string) (string, error)
    (*Store) SetMark(ctx, source, mark string) error
    (*Store) MoveMark(ctx, source, from, to string) (bool, error)
        // only from where it was read: false when it has moved since
    (*Store) Dump(ctx, func(Row) error) error    // everything, one snapshot
    (*Store) Load(ctx, iter.Seq2[Row, error])
        (Loaded, error)          // into an empty database only
    (*Store) Reached(ctx, copy string) ([]byte, error)    // nil: none
    (*Store) Forget(ctx, copy string) error
    (*Store) FindLines(ctx, copy string, refs []int64)
        ([]stream.Line, error)
    (*Store) AddLines(ctx, copy string, []stream.Line) error
    (*Store) Lapse(ctx, before time.Time) error
    (*Store) Held(ctx, session string, keys []string) (int64, error)
    (*Store) Marked(ctx, prefix string) (map[string]string, error)
    (*Store) Identify(ctx, asked string) ([]Identity, error)
    (*Store) PutReached(ctx, stream.Session, []stream.Item,
        stream.Reach) (added int, err error)

`Stored` is the id, the ref, the time, the medium, the `*vulturev1.Event`,
and `Held`: each session holding it, the position and line there, and the
name and title that session has now.

`Standing` is a session's number, key, platform, id, parent and name, with
a mark that changes whenever its row is written, as every Put and Replace
does. marks are compared for equality only.

a reader that keeps who holds what reads `Holdings` of the sessions whose
marks moved. a fork of stored events, a parent learned late and a dropped
shared event make no new event and no new generation.

a **ref** is the first 16 bytes of the sha-256 of the item's key, written
in hex. it is what the events table holds in place of the key. a prefix of
one is a short cite that outlives the transcript.

`Identify` gives the sessions an id can mean, at most four: the key if it
is one; else those with that platform id, or `platform:id`; else, from 8
characters, those whose id begins so. it reads the two indexes of the
sessions, never the table.

## asking

- `Refs` takes 1 to 32 hex digits, in lower case, and gives the events
  whose refs begin so, in the order of their refs. anything else is an
  error.
- `Around` reads the neighbours in every session that holds the event, each
  event once.
- `Get`, `Around` and `Cited` give `ErrNotFound` when there is nothing.
  `Get` does so if any one id asked for is not stored.

## text in blocks

- an event is marshalled with protobuf and laid in a block, a run of
  neighbouring events of one session, up to 128 KB before compression. the
  block is one zstd frame, with its checksum. a row says which block an
  event is in, where it starts and how long it is.
- results go in blocks of their own, apart from the rest. they are most of
  the bytes, and reading what was said must not unpack them.
- a later `Put` to a session adds to its last block while there is room, so
  that a live session read every few seconds does not leave a block for
  each reading. bytes already laid never move.
- an event larger than a block has one to itself.
- a block goes when no event is left in it.
- the block column is stored without Postgres's own compression.

## what a row has

what a span asks about and no more: time, kind, role, medium, block, start,
length. kinds and roles are numbers. everything else is in the event.

the event's own cite is kept without its session and line, which are those
of one holder. the place has the line, and reading puts back the session
and line of the first holder. other cites within an event stay as written.

the first holder is, of the sessions holding the event, the one the store
saw first. an older session that takes an event up later becomes its first
holder, so **an event's cite can change**. `Held` has every holder.

## what holds

- an event comes back equal, by `proto.Equal`, to the one put, but that its
  cite names the first holder.
- nothing is cut short, and there is no limit on a result but Postgres's.
- what cannot be kept as given is an error that names the item: a string
  that is not utf-8 is one, since protobuf refuses it.
- a block that does not unpack, does not match its checksum or is missing,
  and bytes that are no event, are `ErrDamaged`, in an error that names the
  event. it is never an empty answer, and a failing database is not it.
- a read of many events that meets damage gives those it can, and a
  `*Damage` error with the ids of the rest.
- damage does not stop writing. a session whose last block is damaged
  begins a new one, and the damaged one is left as it is. `Replace` stores
  a damaged event afresh if no other session holds it, and else leaves it.
- ids rise in commit order, so a reader that follows them misses nothing.
- after much has been added, the store has Postgres analyze the tables whose
  plans depend on it, after the write has returned and without holding up
  another. `Close` waits for that.
- `Put` and `Replace` are all or nothing, and `Put` again is harmless.
- `After` gives at most `limit`, and fewer when the events are large: about
  1 MiB of them, and one at least. only an empty answer says there are none.
- `ReplaceFrom` is `Replace` of items as they are read, about 1 MiB at a
  time in one transaction, so it holds no more for a longer session. a large
  item goes alone. an error from the items leaves what was there.
- it holds the writers' lock while the source is read. the first batch is
  read before it begins, and the database ends a transaction left idle for a
  minute, so `serve` never rests more than 10 s at once.
- `Replace` tells a changed event by `proto.Equal`, not by its bytes, which
  protobuf does not promise to keep the same.
- `Dump` shows every session, event with its holders, name and mark as they
  were at one moment, while writing goes on. events come block by block, so
  it unpacks one block at a time and holds no session whole. one that cannot
  be read is shown as lost, and stays lost.
- `Load` puts that back under the same ids, in one transaction. a database
  that holds anything is `ErrNotEmpty`, and an error leaves it empty.
- after a `Load` the blocks have new numbers, the counts are made afresh,
  and the generation is the new database's, so an index is rebuilt.

## how far a copy was read

for a transcript that is read on ([reading.md](reading.md)), the store holds
two things by copy: a state, which is opaque here, and an index of lines by
the hashes each can be found by. the index is never read whole.

- `PutReached` is `Put`, and saves the state, the last lines and the marks
  its `Close` gives in the same transaction. a crash leaves them behind the
  events or level with them, never ahead.
- `AddLines` commits on its own, so a long first read holds few in memory.
  lines past what the state covers are passed over by the reader.
- `Forget` drops a copy's state and lines together, so neither is ever
  trusted without the other. `Lapse` does so for every copy whose file was
  last written before a time.

## tallies

`Latest` gives a tally of all a span takes in without reading it. The store
keeps counts of events by UTC day, kind, role and **the set of sessions
that hold them**, and changes them in the statement that changes places.

- an event that several hold is counted once, as it is read once: the
  tally sees which of its holders the span follows, and what they are
  called and where they ran at the time of asking. a rename costs nothing.
- a span's whole days come from the counts. only the part of a day at
  either end is read from events, so the cost grows with sessions and days,
  and with how busy those two part days were, not with the span's events.
  the database adds them up by month before sending them.
- `Tally.Undated` is how many untimed events the span's who and kinds take
  in, whatever its times and roles. a time span leaves them out, and this
  says how many without asking twice. only `Latest` fills it.
- a store made before the counts has them made when it is next opened,
  holding the writers' lock while it reads every event.
- the counts also show how far back a limit reaches, so the events
  returned are looked for no further back than that, nor, for a span with
  no end, past the last day that has any.
- `Among` still counts the ids it is given, one by one.

## names

a name is a vulture `Name` event, put like any other. what a session is
called is the last of its agent names, by position. its title is the last
custom title, or else the last generated one, or else the title in `About`.
names are for the reader to leave out when they are another session's.

## not here

no redaction, no access rules, no choice of which events to keep: the
reader of a platform decides what to give, and the store keeps it.
