# backup

`karl backup` writes all karl holds to one file, and `karl restore` puts it
into an empty database. the file is encrypted when the config has a key to
encrypt it to, and not when it has none.

the restored karl is the same karl: the same sessions, events, names and
holders under the same ids, and the same places read to.

## the commands

    karl backup --into FILE [--share N]
    karl backup --check FILE [--identity PATH]
    karl backup --dry-run
    karl restore --from FILE [--identity PATH] [--share N] [--dry-run]

- `--into` makes a new file, never writing over one. it is written as
  `FILE.partial`, readable by its owner only, and named `FILE` when whole.
  a run that fails takes the partial file away. one that is killed leaves
  it, and the next run says so and stops.
- it is taken from one moment of the database while karl serves and
  collects. what arrives after that moment is not in it.
- `--check` reads a backup whole and says what is in it. it needs no
  database, and the private key only for an encrypted file.
- `restore` needs `database` set in the config, naming an empty one. it is
  one transaction: a file that is cut or altered leaves the database empty.
  restore before starting karl on that database, since anything karl
  collects makes it not empty. karl builds its search index when it runs.
- `--dry-run` writes nothing. of `backup` it says how large the file would
  be; of `restore` it is `--check`.
- each says whether the file is encrypted.

## encrypted or not

with no `backup-key` line in the config the file is not encrypted: anyone
who has it can read every conversation in it. `backup` then says
`not encrypted: no backup-key is set`.

a line that is misspelled is refused as any unknown line of the config is,
and a key that will not do stops the backup. neither falls back to writing
it in the clear.

`--check` and `restore` tell the two apart by the first bytes of the file.
one that is not encrypted asks for no key and does not wait on the input.

## keys

encryption is [age](https://age-encryption.org)'s, and karl has none of its
own. make a key where the backups can be read, and keep the private half
away from this machine:

    age-keygen -pq -o karl.key    # prints: Public key: age1pq1...

and in `~/.config/karl/config`, a line for each public key that should be
able to read a backup:

    backup-key age1pq1...

`backup` needs only public keys. for an encrypted file `--check` and
`restore` take the private key from `--identity PATH`, the file
`age-keygen` wrote, or else from the input:

    karl restore --from karl.backup < karl.key

it is not stored, and no message repeats it. karl keeps its own database as
it always has: this protects the file, whose name, size and date are still
there to see.

## what is in it, and what is not

in it: every session, with the names and titles it goes by; every event,
with its cite, time, kind, role, medium and each session that holds it;
every name event's entry; and how far each source was read.

not in it: the search index, which is built again; what was measured; the
config; and the state and line index that let a large transcript be read on
([reading.md](reading.md)), in the tables `reaches` and `reach_lines`.

it is karl's records and not a Postgres dump, so it does not depend on a
version of Postgres or on how karl lays out its tables.

leaving those two out costs a read. after a restore a transcript that has
not changed is still passed over, by its mark. a large one that has changed
is read whole, once, as the first time: for the largest that is minutes and
some hundreds of MB of memory. nothing is stored twice.

## reading one without karl

    age -d -i karl.key karl.backup | zstd -d | head    # encrypted
    zstd -d < karl.backup | head                       # not

it is one zstd stream holding UTF-8 lines, and when encrypted that stream
is inside one [age](https://age-encryption.org/v1) file. an age file begins
`age-encryption.org/`, and a zstd stream with the bytes `28 b5 2f fd`.

each line is a JSON object with one member,
whose name says what the line is. this is version 1.

the first line:

    {"karl backup":1}

then, in this order, `session`, `event`, `name` and `mark` lines:

    {"session":{"sid":1,"key":"claude:made","platform":"claude",
      "native":"made","parent":"","about":"…base64…","about_title":"",
      "called":"","title":"","first":1767323045000000,"last":1767323045000006}}

    {"event":{"id":7,"ref":"9f2c…32 hex…","at":1767323045000006,
      "kind":1,"role":1,"medium":"","body":{"turn":{"texts":["made"]}},
      "places":[[1,4,12]],"block":{"sid":1,"results":false}}}

    {"name":{"sid":1,"event":7,"position":4,"kind":1,"text":"made"}}

    {"mark":{"source":"collect:…","mark":"…"}}

and last:

    {"end":{"sessions":1,"events":1,"places":1,"names":1,"marks":1,
      "sha256":"…64 hex…"}}

(the examples are broken here to be read; in the file each is one line.)

- **strings that are bytes.** `key`, `platform`, `native`, `parent`,
  `about_title`, `called`, `title`, `medium`, `text`, `source` and `mark`
  are a JSON string when they are UTF-8, and `{"base64":"…"}` when not.
- **`about`** is base64 of a `vulture.v1.Session` message.
- **`body`** or **`data`** is a `vulture.v1.Event` message: `body` in
  protobuf's JSON form, `data` as base64 of its protobuf encoding. the
  schema is [vulture](https://github.com/the-vorrh/vulture)'s, and
  `protoc --decode_raw` reads the bytes without it.
- **a cite** in an event has no session or line, since each holder has its
  own. karl gives it those of the holder of the least `sid`: the line in
  `places`, and the id in the session's `about`.
- **`ref`** is the first 16 bytes of the SHA-256 of the item's key, in hex.
- **`at`**, `first` and `last` are microseconds since 1970-01-01 UTC, and
  absent when not known. `role` is absent when the event has none.
- **`places`** are `[sid, position, line]`, one for each session holding the
  event.
- **`block`** is on the first event of a run that was stored together. a
  restore uses it to lay them together again. readers may ignore it.
- **`lost`** is true of an event that could not be read from the database
  when the backup was made. it has no `body` or `data`, and `end` counts
  these in `lost`.
- **`end`** counts the lines of each sort, and `sha256` is of every byte of
  every line before this one, newlines included. nothing follows it. a file
  without it, or whose counts or hash differ, is not whole.
- **damage** in a file that is not encrypted is found by those and by zstd's
  checksum of the content. nothing says who wrote it, so they do not guard
  against someone meaning to change it.

new members of a line, and new sorts of line, are a new version. karl reads
only the version it writes, and says so of another.

### which of the two an event is

an event is written as `body` only when reading that JSON back gives exactly
the bytes karl stored, and it is no longer than 1 MiB. otherwise it is
`data`.

JSON is readable without karl, and it compresses better: text in base64
does not line up with the same text elsewhere, and on made events of source
code the file was half as large again.

but protobuf's JSON form leaves out a field the writer's schema does not
know, so an event from a later vulture would lose it. comparing the bytes
finds that, and such an event goes as bytes, which keep it.

long events go as bytes because reading and writing them as JSON holds too
many copies at once.

a `body` with a member the reader's vulture does not know is an error, not
something left out: the backup was made by a later karl.

## ids

a restore keeps every session and event id, and numbers the blocks again.
nothing outside the database depends on them but the search index, which is
rebuilt: what an agent is shown to cite is a prefix of a ref, or a
platform's session id and line, and both are in the backup.

a source is read on from its mark, which names the source's path. restored
to a machine where the transcripts are elsewhere, karl reads them again,
and stores nothing twice, since events are told apart by their keys.
