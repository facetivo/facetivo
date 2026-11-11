package tooling

// StoredObject is bytes about to be put away, and what the caller knows about them.
//
// It is what the run hands the store, not what a tool returns — what a tool returns is its own
// business. This is the handful of things an object has to be able to say about itself afterwards:
// what produced it, the call it came from, and the prefix it goes under.
//
// It lives here rather than in the domain that stores it because two of them are involved and
// neither owns the other: the run reads the words out of the arguments, and the store writes the
// bytes down.
type StoredObject struct {
	GroupID string
	Kind    string
	// Origin is the call it came from. It is what a sweep months later reads to decide whether
	// anybody still has a reason to hold these bytes.
	Origin string
	// Prefix is what it goes under, taken as a string, and Meta is the rest of what it is. Both
	// empty for bytes that are only drawn in the reply that asked for them.
	Prefix string
	Meta   map[string]string
	Body   []byte
}
