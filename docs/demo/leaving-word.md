# the demo of karl mail

two claude codes, called ada and bo, have karl's Stop hook and no tool. robin
tells ada something that bo should know, and then asks bo about page one. it
needs no model of your own, and not crush, codex or opencode. the rest of what
it needs is on [the first demo's page](README.md):

```sh
export PGHOST=/where/postgres/listens
docs/demo/mail.sh first
```

the gif is `/private/tmp/orca/takes/first/mail.gif`. what each is told about
the other is in [MAIL.md](MAIL.md).
