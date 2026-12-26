# a Postgres for karl

karl keeps what it reads in one Postgres database, and makes its own tables
there. it needs a Postgres that is running, and an empty database in it. if you
have never run one, take the first way below. it is three commands.

karl is developed on Postgres 18. it also set itself up on 14, the oldest we
have tried.

## with homebrew

    brew install postgresql@18
    brew services start postgresql@18
    "$(brew --prefix postgresql@18)/bin/createdb" karl

and in karl's config:

    database postgres:///karl?host=/tmp

this Postgres starts again when you log in. the long path in the third line is
there because homebrew keeps the programs of `postgresql@18` off your `PATH`. a
plain `createdb` is not found, or belongs to another version.

if you run a Postgres already, it has the place this one wants, and the second
command will not work. use the one you have: `createdb karl` is then all you
need.

## one of karl's own

this one is for karl alone. it keeps its files where you say and it is not on
the network, not even for this machine. only you can open it.

    export PATH="$(brew --prefix postgresql@18)/bin:$PATH"
    P=/somewhere/karl-postgres

    initdb -D $P --locale=C.UTF-8 -E UTF8 --auth-local=peer --auth-host=reject
    echo "listen_addresses = ''" >> $P/postgresql.conf
    echo "unix_socket_directories = '$P'" >> $P/postgresql.conf
    pg_ctl -D $P -l $P/server.log -w start
    createdb -h $P karl

and in karl's config, with the same folder:

    database postgres:///karl?host=/somewhere/karl-postgres

keep that path under 80 letters, since a socket lives in it, and put no spaces
in it. give it a folder that is not karl's `dir`.

nothing starts this one when your machine does. [up.sh](../contrib/up.sh)
starts it and then karl, whichever of them is down, and can be run at any time:

    contrib/up.sh /somewhere/karl-postgres

## on linux

nobody has run karl on linux yet that we know of. on debian and ubuntu this
should do it:

    sudo apt install postgresql
    sudo -u postgres createuser "$USER"
    sudo -u postgres createdb -O "$USER" karl

with `database postgres:///karl?host=/var/run/postgresql` in karl's config.

## did it work

    karl start
    karl state

`up to date at` with a time means that all is well. karl may be started before
its database is there: it waits, looks again by itself, and `karl state` says
what it is waiting for.

| `karl state` says | what to do |
| --- | --- |
| `start Postgres` | it is not running, or `host` in the config is not where it is |
| `it has no database of that name` | the `createdb` line above |
| `does not let this user in` | put yourself in the config: `postgres://NAME@/karl?host=…` |

Postgres's own words are after karl's. they are also in its log: `server.log`
above, or the one in the folder `$(brew --prefix)/var/log` with homebrew.

## later

- **a newer Postgres.** the files of one version are not read by the next. make
  a [backup](backup.md) with karl, set up the new one as above, and restore.
- **how big it gets.** `karl state` says how much disk is free, and karl stops
  collecting before it runs out.
- **starting over.** karl can read everything again from your agents'
  transcripts, but only what is still there. some harnesses delete old
  sessions, and then karl has the only copy. so make a backup before you delete
  a database.
