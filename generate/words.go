package generate

import (
	"fmt"
	"math/rand/v2"
	"strings"
)

// platforms are where the made sessions ran. None of them exists.
var platforms = []string{"brindle", "quillon", "marrow"}

// tools are the made tools that filler calls.
var tools = []string{"look", "list_files", "run_check"}

// formerName is what one agent was called before it was renamed.
const formerName = "Pipkin"

// agentNames are what agents are called.
var agentNames = []string{
	"Bramblewick", "Thimbleby", "Quillfern", "Mossop", "Fennimore",
	"Dapplegate", "Wrenlow", "Pottinger", "Sorrelby", "Cobblestone",
	"Nettlefold", "Harebell", "Juniperkin", "Larkspur", "Mugwort",
	"Orrery", "Puddlefoot", "Rushlight", "Samphire", "Teasel",
	"Umberlee", "Vetchling", "Wimble", "Yarrowby",
}

// elsewhere are projects that only near misses name.
var elsewhere = []string{"almshouse", "boathouse", "smokehouse"}

// projects and subjects are what facts are about. Filler may name a
// project but never a subject, so that filler states no fact.
var (
	projects = []string{
		"lighthouse", "orchard", "kite", "ferry", "bakery", "windmill",
		"apiary", "tannery", "quarry", "glasshouse", "foundry", "dairy",
		"ropewalk", "cannery", "observatory", "brickyard",
	}
	subjects = []string{
		"crates", "jars", "lanterns", "barrels", "ledgers", "ribbons",
		"baskets", "bottles", "tickets", "spindles", "pebbles", "sacks",
		"trays", "bobbins", "tokens", "scrolls",
	}
	arrangements = []string{
		"by colour", "by weight", "by arrival week", "by height",
		"by the maker", "in pairs", "in rows of nine", "by age",
	}
	causes = []string{
		"a loose hinge", "a clock that runs slow", "a torn label",
		"rain through the roof", "a doubled count",
		"a sleepy night shift",
	}
	reasons = []string{
		"the totals drifted after midnight",
		"the old rows were counted twice",
		"the headings no longer matched the shelves",
		"winter stock would not fit the columns",
	}
	nonsense = []string{
		"flumberjack", "quizzlemint", "snorbleton", "plimwhistle",
		"grobbinsnoot", "wuzzlefork",
	}
)

// The parts of filler sentences.
var (
	nouns = []string{
		"morning", "letter", "garden", "kettle", "river", "window",
		"road", "meadow", "cellar", "weather", "harbour", "stairway",
		"notice", "bench", "chimney", "gate", "path", "market",
	}
	adjectives = []string{
		"quiet", "green", "narrow", "early", "damp", "bright", "plain",
		"heavy", "distant", "warm", "crooked", "patient",
	}
	verbs = []string{
		"follows", "crosses", "reaches", "covers", "passes", "meets",
		"watches", "needs", "holds up", "waits for", "turns toward",
	}
	adverbs = []string{
		"again", "slowly", "today", "as before", "after lunch",
		"without fuss", "for now", "once more",
	}
)

// opening is how the filler of some kinds begins.
var opening = map[slot]string{
	sums:    "Summary of the talk so far. ",
	reminds: "A reminder from the harness. ",
}

// pick takes one of a list by chance.
func pick(r *rand.Rand, from []string) string {
	return from[r.IntN(len(from))]
}

// sentence is one sentence of filler.
func sentence(r *rand.Rand) string {
	place := nouns
	if r.IntN(4) == 0 {
		place = projects
	}
	return fmt.Sprintf("The %s %s %s the %s %s %s.",
		pick(r, adjectives), pick(r, nouns), pick(r, verbs),
		pick(r, adjectives), pick(r, place), pick(r, adverbs))
}

// passage is a few sentences of filler.
func passage(r *rand.Rand) string {
	said := make([]string, 1+r.IntN(3))
	for i := range said {
		said[i] = sentence(r)
	}
	return strings.Join(said, " ")
}

// listing is what a tool gives back: so many lines.
func listing(r *rand.Rand, lines int) string {
	said := make([]string, lines)
	for i := range said {
		said[i] = sentence(r)
	}
	return strings.Join(said, "\n")
}

// callInput is the input of a filler call.
func callInput(r *rand.Rand) string {
	return fmt.Sprintf(`{"path":"/made/%s/%s.txt"}`,
		pick(r, projects), pick(r, nouns))
}
