package tooling

// providerOf is one domain's answer to "what do you offer": a name, the tools, and what a model
// has to be told to use them well.
type providerOf struct {
	name         string
	tools        []Tool
	instructions string
}

func (p providerOf) Name() string         { return p.name }
func (p providerOf) Tools() []Tool        { return p.tools }
func (p providerOf) Instructions() string { return p.instructions }

// ProviderOf is how a domain offers its tools: the catalogue entry is written where the tools are,
// because that is the only place that knows what they take.
func ProviderOf(name, instructions string, tools ...Tool) Provider {
	return providerOf{name: name, instructions: instructions, tools: tools}
}

type replyChartProvider struct {
	Provider
	charts string
}

func (p replyChartProvider) Instructions() string {
	return p.Provider.Instructions() + "\n\n" + p.charts
}

// WithReplyChartInstructions adds guidance for rendering charts in assistant replies.
func WithReplyChartInstructions(provider Provider, charts string) Provider {
	return replyChartProvider{Provider: provider, charts: charts}
}
