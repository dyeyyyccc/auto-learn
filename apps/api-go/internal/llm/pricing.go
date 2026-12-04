package llm

// Model choice and prices.
//
// Two calls with opposite priorities. Propose runs on every submission with
// the reader watching a spinner, so it takes the cheap model. Card fires only
// after the reader has committed by opening a gate, so it can afford to think.
const (
	ProposeModel = "gpt-5.6-luna"
	CardModel    = "gpt-5.6-terra"
	// The speaking partner's reply: same model as propose and for the same
	// reason, so it shares its price row.
	ConverseModel = ProposeModel
)

// Price is USD per 1M tokens.
type Price struct {
	Input, CachedInput, Output float64
}

// Prices is code rather than a comment because spend is counted from it: a
// number with a job gets noticed when it goes stale.
var Prices = map[string]Price{
	ProposeModel: {Input: 1, CachedInput: 0.1, Output: 6},
	CardModel:    {Input: 2.5, CachedInput: 0.25, Output: 15},
}

// Cost prices one call. priced is false for a model with no row in the
// table, which means the model was changed without its price.
func Cost(model string, usage Usage) (usd float64, priced bool) {
	price, ok := Prices[model]
	if !ok {
		return 0, false
	}
	uncached := max(0, usage.InputTokens-usage.CachedInputTokens)
	return (float64(uncached)*price.Input +
		float64(usage.CachedInputTokens)*price.CachedInput +
		float64(usage.OutputTokens)*price.Output) / 1_000_000, true
}
