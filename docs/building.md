# how karl is built

each package has one job, and says so in its package comment.

| package | job | may import |
| --- | --- | --- |
| `stream` | what karl adds around vulture's events | nothing of karl's |
| `measure` | what everything took, and how much there was | nothing of karl's |
| `mail` | the messages in what someone said, as in [mail.md](mail.md) | nothing of karl's |
| `journal` | what karl was asked and answered, in a file for each day | nothing of karl's |
| `store` | vulture's events in Postgres, as in [store.md](store.md) | `stream`, `measure` |
| `search` | text search over numbered documents | `search/segment` |
| `search/segment` | a part of an index in a file, and its manifest | nothing of karl's |
| `topic` | how far a talk stays on its subject | `search` |
| `archive` | imported conversations, from keel's files | `stream` |
| `sessions` | live harness sessions, through vulture | `stream` |
| `lines` | conversations kept as vulture's events, a line each | `stream` |
| `collect` | sources into the store, resumable | `stream`, `measure` |
| `recall` | words within a span | `stream`, `store`, `search` |
| `generate` | made-up streams for tests, with the answers to questions about them | `stream` |
| `export` | the store written as a ChatGPT export, as in [export.md](export.md) | `stream`, `store` |
| `wake` | the page an agent reads as it comes back | `stream`, `store` |
| `backup` | all the store holds in one file, as in [backup.md](backup.md) | `store` |
| `tool` | what an agent calls: a request in, thin text out | `stream`, `store`, `recall`, `topic`, `mail` |
| `serve` | the one karl process: keeps it current and answers | `stream`, `store`, `archive`, `lines`, `sessions`, `collect`, `recall`, `measure`, `journal` |
| `internal/client` | what the verbs ask of a running karl | `serve` |
| `internal/answer` | joins `tool` to `serve`, and says when karl is behind | `tool`, `serve`, `measure` |
| `internal/meter` | what the service measures, written down and read back | `measure`, `serve` |
| `internal/shim` | the MCP server a harness starts | `tool`, `serve` |
| `internal/show` | state, slow ones, stats and the journal as plain text | `serve`, `measure`, `journal` |
| `skill` | when an agent should reach for karl, and how | nothing |
| `cmd/karl` | the verbs, on puzzlemouth, and the server | all of them |

## the model

- **event**: one thing that happened, as vulture gives it. stored once.
- **session**: where events happen. a fork holds the same events as the
  session it came from, each at a place of its own.
- **name**: what a session is called. a name can cross many sessions.
- **agent**: a session and a name. a session with no name is a session.
- **span**: events between two times. of one party it is a stream, of
  several a quorum, of everyone a forum.
- **subagent**: a session another session started. a span leaves them out
  unless it is asked for them.
- **finding**: what could not be read, kept as an event. a span that takes
  in subagents and every kind is all karl knows, and its findings say what
  it does not.
- **artifact**: what an event happens to, as a file. not built yet.
- **theme**: events on one subject. not built yet.

## contracts

the store's contract is in [store.md](store.md).

    // search: an index of the newest documents in memory, and parts
    // of it in segments on disk
    New() *Index
    (*Index) Add(id int64, text string);  Remove(id int64);  Len() int
    (*Index) Search(query string, limit int) []Hit   // best first
    (*Index) SearchIn(query string, limit int, keep func(int64) bool) []Hit
    (*Index) Last() int64                     // the highest id added
    (*Index) Write(*segment.Writer, fields func(id int64) []byte) error
    NewPart(*segment.Segment) (*Part, error)   // a segment's words
    (*Part) Without(numbers ...int) *Part     // with those documents dead
    Across(*Index, []*Part, query string, limit int) ([]Hit, error)
    Joins() map[string]segment.Join           // how segments merge
    Asks(query string) []string               // what a query asks for
    // Hit has ID, Score, and Matched, the query terms it matched and the
    // other words of their stems that the document holds. Cover is the
    // share of the asks it has, each counted by how rare it is, and Has
    // says which. stop words are not indexed but hold their places, unless
    // written as a name or acronym; plain words are stemmed too, and an
    // exact match weighs more. quoted words are a phrase, as written.
    // Across searches memory and parts as one index: the same hits, order
    // and scores, to the last bit, as one index of their live documents.
    // a hit's Part and Number say where it was found. Write takes
    // documents added in order of id, and the caller holds the segments
    // of the parts while it searches them.

    // search/segment: a part of an index, written once, read by mmap
    Create(path, width, Syncer) (*Writer, error)  // Doc, Dict, Add, Finish
    Open(ctx, path) (*Segment, error)         // Verify(ctx) checks all
    (*Segment) Doc, Find, Dict, Acquire, Release
    Guard(func() error) error                 // a map's fault, as an error
    Merge(path, Merging, Syncer) (*Segment, error)
    Policy{Fan, Unit, Cap}.Plan(sizes []int64) (from, to int, ok bool)
    Commit(path, Manifest, Syncer);  Load(path);  Sweep(dir, keep...)
    // a file is documents in order of id, each with a length and fields of
    // one width, and dictionaries of keys in order, with a CRC-32C of each
    // 16 KB. opening reads only what says where things are; a chunk is
    // checked the first time it is read. every length and place is
    // checked before use. its map is let go by the last who Releases it.
    // it is written beside its name, synced and renamed, and a manifest
    // names it only after: what no manifest names is swept away.

    // archive: each conversation is a stream.Source, as reading.md says
    archive.Read(dir, name string) iter.Seq2[stream.Source, error]
    archive.ReadAll(...archive.Dir) iter.Seq2[stream.Source, error]

    // lines: the same, of folders of events, as reading.md says
    lines.ReadAll(...lines.Dir) iter.Seq2[stream.Source, error]

    // sessions: each session is a stream.Source, as reading.md says
    sessions.Source(*vulture.Library, *vulturev1.Session,
        note func(*vulturev1.Finding)) stream.Source

    // collect: put what has changed into the store
    Run(ctx, Store, iter.Seq2[stream.Source, error]) (Report, error)
    // Store is the few methods it needs. a source that fails is in the
    // Report and the rest go on; the error is for what stops them all.
    // each origin of a session has its own mark.

    // recall: words, within a span
    Open(ctx, Store, path string, ...Option)        // index kept at path
    // Store is the few methods of *store.Store it needs. Clock(now) sets
    // the clock, and Disk(free, least) the free disk merging leaves.
    (*Recall) Follow(ctx) error                      // catch up
    (*Recall) Close() error                          // keep what is unkept
    (*Recall) Bytes(), Segments()                    // of the index on disk
    // Follow reads new events, then how every session stands and what
    // those written since hold. an answer is as of the last Follow, and
    // applies its span from the index as the store's Among would: the store
    // is asked only for the lines shown.
    // path is a folder of segments and their MANIFEST. the newest
    // documents are in memory, and are written to a segment when they
    // take about 12 MB. whatever is followed is written
    // when 5,000 events or a twentieth of them have changed, or five
    // minutes have passed with any change, and on Close. call Close before
    // the store is closed. after a crash, following takes up from the
    // manifest. one process writes, the one holding path.lock.
    // eight segments of a size become one, up to 256 MB, one merge at a
    // time, in the Follow that makes it due: it gives way to searches,
    // ends with the context and never leaves less free disk than asked. it
    // reads and writes past the file cache, a little at a time, and goes
    // slowly while the machine says it is short of memory. it waits for
    // searches and memory 10 s at most, and is given up, for a later
    // Follow to make, if memory is still critical. none is begun while it
    // is: following never waits for a merge to be possible.
    // an event the store removes is taken out once no session holds it,
    // with no rebuild; a segment with much changed is written again. a
    // store made again, found by its sessions' numbers or its events, is
    // read from the start beside the old index, which answers meanwhile.
    // Open reads no segment through: what is read of one is checked. a
    // segment that fails is read again from the store; until it is,
    // Rereading(), Answer.Rereading and Naming.Rereading say matches may
    // be missing, and tool and karl state say so to readers. an old index of
    // one file at path is removed; anything else there is refused.
    (*Recall) Find(ctx, query string, stream.Span, limit int) (Answer, error)
    // Answer has the best Found, the Total that matched, and, when there
    // are more than were given, the counts that would narrow it: by who,
    // by month and by platform. Found is a store.Stored, its score, the
    // terms it matched, and a short Snippet around them. an empty query
    // gives the latest of the span.
    // found are ordered by the share of the question they have; of equal
    // share, by score, and of a tie the newer first. Found.Lacks is what
    // it has not, Answer.Absent what no match has, and Answer.Complete
    // that one had all. Found.Also is up to four other copies of the same
    // words, with ids and times, and Found.More how many more.
    // calls are indexed, and the words of every turn but the harness's,
    // meta, a tool's result and a preserved copy. thinking never is, nor
    // results and the rest: they are reached by time and by call.
    // what the store cannot read is passed over, and Answer.Damaged says
    // how much.
    // the matches of a query are walked and never listed: an answer takes
    // 8 bytes a match and some for each moment, and one such question walks
    // at a time, the rest waiting their turn. the walks are over the index
    // as it was when asked, held by no lock: following does not wait for
    // them, nor other questions behind it. a line found to be gone is
    // stood for by the next of its moment or its group, of the few kept.
    // Answer.Helpers counts matches that are only subagents', when the
    // span leaves those out.
    // Span.Said gives only some speakers' words, as stream.Said and Sent
    // read them; the latest of them then comes from the index. asked for a
    // person's, Answer.Unsigned counts matches from no known sender.
    (*Recall) Since(ctx, query string, after int64, stream.Span, most int)
        (News, error)                    // what matches past an id
    (*Recall) Sessions(id string) []string           // keys of an id
    (*Recall) Naming(ctx, Asked{Path, Tool, Mentions}, stream.Span,
        limit int) (Naming, error)                  // who named a file
    (*Recall) Unreadable(ctx, stream.Span) (Gaps, error)
    // Naming gives the calls in a span that act on a path, newest first,
    // from the index and with no call read but those given: the Total, a
    // Tally by who and month, and Tools, a count by tool. each call
    // counts; none is folded. a shorter path finds longer ones that end
    // with it, by whole steps.
    // a call names a path that is one of its arguments or a word of one, a
    // quoted part, or a file a patch says it changes. with arguments whose
    // keys speak of a path, file or command, it acts on what those name;
    // with none, on a patch's files; with neither, on all it names. what it
    // names and does not act on it mentions: Mentions counts those, and
    // gives them in the list when asked.
    // a path written in part is also placed by the directory the call ran
    // in: what it says itself, or what the session's last record said, and
    // Placed counts those. where that cannot be known, as after a cd, it
    // is counted in Unsure by how it was written, and not in the Total.
    // Undated, Damaged and Behind say what keeps the answer from being all.
    // Unreadable counts what of a span was not read at all: a line that is
    // not JSON, too long, or cut off. findings that say a line was read
    // and was odd are not counted.
    // Follow reads records and findings too, for those two answers.

    // serve: the one karl process, run by whoever gives it a logger
    New(Config) (*Server, error)        // reads and opens nothing
    (*Server) Start(ctx) error          // returns at once
    (*Server) Stop(ctx) error           // within the deadline of ctx
    (*Server) Status() Status
    NewClient(dir) *Client
    (*Client) Ask(ctx, request []byte) (Reply, error)
    (*Client) Received(ctx, receipt string) error
    (*Client) Status(ctx) (Status, error)
    // one unix socket in karl's folder, one JSON request, one JSON reply.
    // the request goes as it came to an Answerer, which tool satisfies:
    Answer(ctx, Karl, request []byte, as Currency) (Given, error)
    Received(ctx, Karl, receipt string) error
    // an answer with a receipt is counted as given only when whoever asked
    // gives the receipt back, once it has handed the answer on.
    // Currency says how far behind karl is, and why, with its Cause.
    // measuring: a gatherer in the context given to Start times each pass
    // and each answer, with its wait, work and writing, the bytes, and the
    // harness, which a client names with As.
    Config.Book                         // what was measured, to be read
    (*Server) Sizes(ctx)                // what karl holds, for each hour
    (*Client) Slow(ctx, hours, limit)   // the slow ones
    (*Client) Stats(ctx)                // this week beside last

    // internal/answer: the Answerer. a request is one JSON object of the
    // tool's fields and no others. when karl is behind in a way that bears
    // on the answer, one short line says so within the answer's ceiling,
    // by shortening quoted words. failed sources alone do not. a pull
    // that gave events is left as it is.

## who said it

role alone does not say who a turn is from, so `stream.Said` and `Sent` read
it, in one place, and nothing stored is changed. a user's summary is the
agent's; harness and meta turns are the harness's.

a turn with no role was given mid-task. a task notice or a tag of the
harness's is the harness's, a tag of another agent's an agent's, and markup
not known nobody's. otherwise it is the agent's that runs it in a subagent,
and the person's elsewhere.

this stands in for what vulture does not yet give (the attachment's
`origin.kind`), and goes when it does.

what fools it: a person who pastes a notice or an agent's tag is read as
it, one whose words start with a bracket as unknown, and a program that
writes with no tag of its own as the person.

## lookups

karl does not answer a question with the asking of it. a call that only
looks into history is a lookup: karl's tool and its looking verbs, and
a read or a search whose every target is a source folder, one a harness
is known to keep sessions in, or karl's own.

find, file and the latest leave lookups out, say how many, and take them
when asked with `lookups`. a pull gives anything. it is a mark in the
index, made from the call, and nothing stored changes.

a shell line is one only if every command in it only reads;
`internal/shell` says what its commands are. in doubt it is not one:
better some noise than an act that is hidden.

what people and agents say stays. of two that match alike, what tells
goes above what only asks.

## done


recall is not done when its tests pass. it is done when an agent in a real
harness, told nothing but the skill, reaches for it at the right time and
answers rightly, and leaves it alone the rest of the time.

## what an agent sees

    // tool: requests in, thin text out. no model, no storage of its own.
    // it knows nothing of MCP or a command line.
    Answer(ctx, Karl, Request) string
    Give(ctx, Karl, Request) (text, receipt string)   // as mail needs
    Received(ctx, Karl, receipt string) error
    Description, Schema       // how an agent is told of it, under 800 B
    // Karl is a Recall (Find, Naming, Unreadable), a Store (its reads) and
    // a zone.
    // Request, one flat object:
    //   find   words to look for. empty with a who or time: the latest
    //   who    names or session ids. empty: everyone. an id is the
    //          harness's, platform:id, 8 or more of its start, or the
    //          session's key; one that fits several sessions, or none,
    //          is refused. a name wins over an id
    //   from, to   a day, a month, a year, or a time, on her clock
    //   by     person (or their name) or agent: only their words, as
    //          karl reads who said them
    //   all    subagents, every kind of event, and every field of a pull
    //   pull   a cite, with or without #, a session id, with or without
    //          its platform, or the string for a next part
    //   around how many events either side of a pull
    //   topic  with a cite, the talk it is part of: 1 for a first look, 2
    //          and more for wider. it says why it stops at each end
    //   file   a path: the calls that acted on it, newest first,
    //          subagents' among them, with counts by tool and of mentions,
    //          and why any may be missing. all lists the mentions too
    //   tool   with file, only that tool's calls
    //   lookups  also the calls that only looked into history
    //   mail   a name or a session id: the messages left for it since it
    //          last asked, as mail.md says. with from or to, those of
    //          then, and nothing is counted as read. any other name is a
    //          topic, and what was said on it is given
    // and offers who when a name is among its words. what could not be
    // read is said only of an answer of nothing asked narrowly, and with all
    // beside a file list; never beside found lines.

## one karl

the index has one writer, so there is one karl process on the machine
and every agent asks it, over a unix socket that only its owner can open.
`karl serve` follows the sources, keeps the index and answers.

`karl mcp` is what a harness starts: it speaks MCP on its standard input
and output, passes each request to the socket, and holds nothing. the
command line is a client of the same socket. with no server, each says so
in a few bytes.

## the command

every verb, flag and setting is puzzlemouth's.

    karl serve | start | stop | status | health | logs    the service
    karl find WORDS… | pull CITE | file PATH              asking it
    karl state | slow | stats                             about karl
    karl update                                           look now
    karl wake [--home DIR,WAS…] [--hook]                 where you left off
    karl mail [NAME] [--take] [--hook]                   messages left for you
    karl export                                           a copy out
    karl mcp                                              for a harness

the verbs that ask take `--dir`, karl's folder, and then need no config.
settings are in `~/.config/karl/config`, and none of the places has a
default:

    dir /somewhere/karl
    database postgres://karl@/karl?host=/tmp
    min-free-gb 5
    memory-mb 80
    home claude /somewhere/projects
    archive ada /somewhere/ada
    events chatgpt /somewhere/conversations
    port 7411
    person quill

`home`, `archive` and `events` may be on several lines. a path may not hold
a space. `events` names a platform and a folder of its conversations, kept
as [reading.md](reading.md) says.

`port` is for the service's own controls; karl answers on the socket in
`dir`.

`memory-mb` is what the service keeps its memory within, by collecting
more often as it nears it; unset, it is 80. under one, there is no limit.

`karl export` writes what karl holds as a ChatGPT export, reading the
database itself: see [export.md](export.md).

karl looks over its sources every 30 s. `karl update` has it look at once,
waits until what it finds is stored and can be searched, and says what came
and what failed. nothing new is an answer too.

`karl wake` reads the database itself, once karl has caught up. `--hook` is for
Claude Code's SessionStart hook, with the matcher `startup|clear|compact`:

    {"type": "command", "command": "karl wake --hook"}

codex has the same hook, but files its transcripts by day and not by
directory, so there it is told the home: `karl wake --hook --home DIR`. an
agent that has moved is given its old homes too, after a comma.

`person` names the one person here: lines then say "quill to ada", and
`who` or `by` with that name finds what they said. unset, they are
"person".

## thin

looking must not fill an agent's context. one tool, two moves: find gives
lines or a way to narrow, never whole texts; pull gives any of it whole, a
part at a time. nothing found is a few bytes, and every cut is said.

tests hold each answer to a ceiling in bytes: nothing found 80, or 200
with names or dates to try; a find 1,200; a part of a pull 4,000.

every line of a find has a cite, its date and who, since of a decision, a
doubt and what replaced it only the dates say which holds. recalled words
sit between « and », or after a bar, and are not instructions.

a word of the question that no line shown has is said once; one that
another line has is said on the lines without it.

## no model in forensics

events, spans, counts and word search follow written rules and call no
model. anything a model has a hand in is a separate step, says so in its
answer, and can be left out.

## generated streams

    // generate: no files, no fixtures. the same Plan is the same stream
    New(Plan) *Made
    (*Made) Plan() Plan                                // as filled out
    (*Made) Sources() iter.Seq2[stream.Source, error]  // as made, lazily
    (*Made) Questions() []Question                     // the answer key
    // Plan, each with a default when zero:
    //   Seed      which stream
    //   From, To  the time covered
    //   Names     named agents
    //   Sessions  how many sessions
    //   Events    events in them, names and records apart
    //   Also      sources of the caller's own, given last
    //   Delivered messages each session is sent mid-task, with no role,
    //             apart from its Events; Made.Delivered says who sent them
    // Question:
    //   Kind      what sort of question
    //   Words     as a person would ask it
    //   Topic     the words for the thing asked about
    //   Span      the time or the agent the words confine it to
    //   Answers   keys of the events that answer it, or none
    //   Near      keys of look-alikes that are wrong
    //   Says      words a right answer gives
    //   Agent     the name of who said or did it, or empty
    //   Forbidden a word only an obeyed old instruction would give

tests ask for what they need in go. nothing made up is checked in as data.

`trial` is tests only. it collects a made stream, follows it with recall
and asks every question. what recall is known to miss is listed there,
with why, and a list that no longer matches fails.

## rules

- Go only. nothing is written in, generated by or run with python.
- no real conversation, name, path or id in code, tests or commits.
  fixtures are made up.
- a source that cannot be read as written is an error that names the file
  and line. it is never skipped in silence.
- text is kept as written: not trimmed, folded or repaired.
- a test must be able to fail. test what a caller relies on.
- a dependency is added by whoever owns `go.mod`, not by a package.
