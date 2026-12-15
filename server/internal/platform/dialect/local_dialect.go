package dialect

// local is the dialect a question is written in when it reads only rows the platform keeps.
//
// What it decides is small and it is decided at compile time: how a name is quoted, how a literal is
// spelled, which of the shared function names mean the same thing. Nothing is rendered to a
// statement and nothing is executed — the rows are read in process — so this dialect exists to give
// the compiler an honest answer while it checks the question, not to address an engine.
//
// Time grains and zone shifts are deliberately absent: without them the compiler refuses such a
// question instead of writing one this side has no way to run.
var local = Dialect{
	Name:    "local",
	Literal: standardLiteral,
	Compare: standardCompare,
	Quote:   quoteDouble,
	Call: func(name string, args, _ []string) (string, bool) {
		if name == "text_contains" {
			return textContains("instr", args)
		}
		return standardCall(name, args)
	},
}

func Local() Dialect { return local }
