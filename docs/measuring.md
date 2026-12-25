# measuring

karl's history only grows, so a question that is quick today can be slow in a
year. karl times its own work, and keeps each time beside how much it had to
read and how much it held, so that you can see what is getting slower, and
why.

## looking

    karl slow     the slowest work, stage by stage
    karl stats    each operation this week beside last week: how many, the
                  middle time and the slow end, and how big karl was

start with `stats` to see whether something has changed, then `slow` to see
where the time went.

## what is kept

| | what | when |
| --- | --- | --- |
| counts and times | for every operation and stage: how many, how long, what was read and answered, and failures | one row a minute for each that ran |
| slow work | one operation in full: what was asked, each stage, and what it read | when it passes its limit, and the slowest of every hour |
| size | events, sessions and names, the bytes of each table and index, the search index on disk and in memory, and free disk | every hour, and after a large collection |

it is all in karl's own database, in a schema named `measure`, so one query
can set time beside size. after 30 days the minutes are summed into hours,
and the hours are kept.

**slow work is kept with the words that were asked**, and the path and dates.
it stays in your database with the rest of your history. the counts and times
hold no words, names or ids.

a question is slow at 200 ms, and most other work at 250 ms. following,
storing and collecting have longer limits, set in `measure/measure.go`.

karl does not time single statements inside Postgres. for that, turn on
Postgres's own `pg_stat_statements` and `auto_explain`.

measuring never holds up an answer. if it can't keep up, it drops some of
what it measured and counts what it dropped.

## what was asked

the measuring above keeps the words of slow questions only, and an answer can
be quick and wrong. so karl also writes a journal, a file for each day in the
folder `journal` in its own: every question, which harness and session asked
it, from what directory, and the answer it was given, whole.

    karl journal                  the last ten questions
    karl journal --answers        with each answer as it was given
    karl journal --of NAME        one home's, session's or harness's

troubles, as a full disk or a database gone, are written there as they come
and go. it is not in the database, so it can be read when the database is what
is wrong. nothing is ever taken out of it: about 1 MB on a busy day.

## the names you will see

an operation has a name, and its stages follow it.

- **collect**: list, stamp, read, put, for each platform.
- **put**: wait for the lock, find what is stored, compress, insert, places,
  names.
- **read**: rows, holders, fetch blocks, unpack.
- **recall.find**: search, group, get. it counts matches, moments and lines.
- **recall.naming**: look, behind, narrow, get, for the calls on a file.
- **recall.follow**: after, index, standing, flush, merge. this is the search
  index catching up. it counts merges put off for want of disk (`refused`) or
  memory (`deferred`).
- **recall.open**: segments.
- **recall.over, tool.over**: how a time went, cut into stretches.
- **tool.find, tool.latest, tool.file, tool.pull**: what an agent asked for,
  and the bytes it was given.
- **an answer to an agent**: wait, work, write, and which harness asked.

## timing something new

for anyone working on karl. begin an operation with a context, and whatever
runs under that context is part of it:

    ctx, m := measure.Begin(ctx, "recall.find")
    defer m.End(&err)

    done := measure.Stage(ctx, "narrow")
    // the work
    done()

    measure.Add(ctx, "blocks", n)

if nothing is gathering, as in most tests, these calls do nothing and
allocate nothing. use a small, fixed set of names, and never put words, ids
or paths in one.

times are kept as histograms, since an average hides the slow ones.

## benchmarks

these run on made-up history, never yours, and start a Postgres of their own.

**growth** asks the same questions at several sizes and shows how each stage
grows. look for a stage that grows faster than the history does.

    go test ./trial -run '^$' -bench Growth -benchtime 1x -v \
        -growth 200000,600000,2000000

**memory** shows what karl and its Postgres hold together: at the first load,
at rest, answering, following, and while Postgres tidies up.

    go test ./recall -run '^$' -bench Footprint -benchtime 1x -v \
        -footprint 7000,28000 -pgset 'shared_buffers=16MB'

**collecting** writes large transcripts and watches karl while they are first
read, then added to, then replaced.

    go test ./trial -run '^$' -bench Collected -benchtime 1x -v \
        -collect-mb 60,250

`-collect-what` takes other kinds of source: `rewrite`, `large`, `codex` and
`gemini`. `-collect-exe` measures a karl you built from another tree, to
compare two versions.
