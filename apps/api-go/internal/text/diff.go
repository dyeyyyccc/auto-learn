package text

type diffKind int

const (
	same diffKind = iota
	removed
	added
)

// diffPart is one run of the word-level diff between two wordings.
type diffPart struct {
	kind  diffKind
	value string
}

// Above this the quadratic table stops being free. Nothing in the product can
// reach it, since the cap is three sentences; it guards against a caller that
// changes.
const maxDiffTokens = 1500

// diffWords diffs two versions of the same prose at word granularity.
//
// Whitespace is tokenised alongside words, not collapsed, so that joining the
// same and removed parts reproduces original exactly, and joining the same
// and added parts reproduces revised exactly.
func diffWords(original, revised string) []diffPart {
	if original == revised {
		if original == "" {
			return nil
		}
		return []diffPart{{same, original}}
	}

	a, b := tokenize(original), tokenize(revised)
	if len(a) > maxDiffTokens || len(b) > maxDiffTokens {
		// Coarse, but still honest: "all of this changed".
		return compact([]diffPart{{removed, original}, {added, revised}})
	}

	// lcs[i*width+j] is the length of the longest common subsequence of
	// a[i:] and b[j:]. Filled backwards so the walk below can read it
	// forwards, which keeps the output in reading order.
	width := len(b) + 1
	lcs := make([]int32, (len(a)+1)*width)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i*width+j] = lcs[(i+1)*width+j+1] + 1
			} else {
				lcs[i*width+j] = max(lcs[(i+1)*width+j], lcs[i*width+j+1])
			}
		}
	}

	var parts []diffPart
	for i, j := 0, 0; i < len(a) || j < len(b); {
		if i < len(a) && j < len(b) && a[i] == b[j] {
			parts = append(parts, diffPart{same, a[i]})
			i++
			j++
			continue
		}

		// Ties go to the removal, so a replaced word reads as the writer's
		// wording struck out and the new wording after it: the order it
		// happened in.
		if i < len(a) && (j == len(b) || lcs[(i+1)*width+j] >= lcs[i*width+j+1]) {
			parts = append(parts, diffPart{removed, a[i]})
			i++
		} else {
			parts = append(parts, diffPart{added, b[j]})
			j++
		}
	}
	return compact(parts)
}

// tokenize cuts a string into words and the whitespace between them, each
// its own token.
func tokenize(value string) []string {
	var tokens []string
	start := 0
	var inSpace bool
	for i, r := range value {
		space := IsSpace(r)
		if i > 0 && space != inSpace {
			tokens = append(tokens, value[start:i])
			start = i
		}
		inSpace = space
	}
	if start < len(value) {
		tokens = append(tokens, value[start:])
	}
	return tokens
}

// compact merges adjacent runs of the same kind.
func compact(parts []diffPart) []diffPart {
	var merged []diffPart
	for _, part := range parts {
		if part.value == "" {
			continue
		}
		if n := len(merged); n > 0 && merged[n-1].kind == part.kind {
			merged[n-1].value += part.value
			continue
		}
		merged = append(merged, part)
	}
	return merged
}
