# running karl: a sample

copy this, put your own paths and names in it, and keep it where whoever runs
your karl will look. what is in `<angle brackets>` is yours to
fill in.

| | |
| --- | --- |
| karl | `<path of the program>` |
| settings | `~/.config/karl/config`, in the home of `<who runs it>` |
| karl's folder | `dir` in those settings |
| database | `database` in those settings, on `<host>` |
| who to ask | `<name>` |

## is it up

    karl state

it says `up to date at` with a time when all is well. it ends with an error
when something read did not reach the database, or was of a kind karl does not
know. those are to be looked at, and do not mean that karl is down.

## start

nothing starts karl after a reboot unless you arrange it. a Postgres from
`brew services` is up by itself, so there it is only karl:

    karl start

with a Postgres of karl's own, [up.sh](up.sh) starts both, or whichever is down:

    <path>/up.sh <folder of the postgres>

[a Postgres for karl](../docs/postgres.md) has both ways.

## restart

Postgres can stay up.

    karl stop
    karl start
    karl state

`karl stop` returns before karl has quite ended. if the start is refused, wait
a moment and try again. karl goes on from where it was.

## upgrade

1. read the changelog. some versions read every session again, which can take
   a while on a long history.
2. take a backup, and check it.
3. put the new `karl` in place of the old one, and restart. the running
   service is the old one until you do.
4. `karl --age` says which commit the program is.
5. restart open harness sessions when it suits: each keeps the `karl mcp` it
   started with, which goes on working.

## an agent was given a bad answer

    karl journal                 the last ten questions, and who asked them
    karl journal --answers       with each answer whole, as it was given
    karl journal --of NAME       one home's, session's or harness's

the journal is a file for each day, in the folder `journal` in karl's own. it
can be read when karl or its database is down. a question asked while karl is
down is not in it. karl never deletes these files, and you can.

## something is wrong

| what you see | what to do |
| --- | --- |
| `karl is not running` | start it |
| `the database is not answering` | start Postgres; karl carries on by itself |
| `Postgres is up, but …` | [did it work](../docs/postgres.md), in that page |
| `the disk is nearly full` | make room; `min-free-gb` is the limit |
| `karl is still loading` | wait, and watch `karl state` |
| anything else | `karl journal`, then Postgres's own log |

## back up

    karl backup --into FILE
    karl backup --check FILE

how often: `<say>`. kept where: `<a folder on another disk>`. without a
`backup-key` in the settings the file is not encrypted.

to restore, stop karl, give it an empty database, empty the folder `index`
in karl's own, and run `karl restore --from FILE` before starting it.
