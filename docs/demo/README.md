# the demo in karl's readme

claude and codex are each told one thing. crush, opencode and claude are then
asked for what they were not told. it is one take, with the waits cut.

the demo has a karl, a database and a home of its own. claude code still keeps
its sessions in your `~/.claude/projects`, so your karl may hear of the orca.

codex is only told, because it offers MCP tools in a form our local model
server leaves out. with its usual models it asks karl like the rest.

## record it again

you need the four agents, [vhs](https://github.com/charmbracelet/vhs), tmux,
ffmpeg, Postgres 18's tools, the font Iosevka Term, a claude code login, and a
model behind an OpenAI-compatible server:

```sh
export PGHOST=/where/postgres/listens MODEL_URL=http://127.0.0.1:8081/v1 MODEL=qwen4
docs/demo/take.sh first
```

`take.sh` records the five tapes, and `join.sh` joins them two by two with
ffmpeg. the gif is then in `/private/tmp/orca/takes/first`. takes differ, so
look through it, and keep a good one as `docs/assets/demo.gif`.
