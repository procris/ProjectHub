package domain

// Comparison contains only observations. An absent proof of ancestry is
// inconclusive until both directions have been checked on a complete clone.
type Comparison struct {
	Failed, Empty, Ahead, Behind, Complete bool
	Base, Tip                              string
	Files                                  int
}

func Classify(policy Policy, c Comparison) string {
	switch {
	case !policy.Enabled:
		return "disabled"
	case c.Failed:
		return "unknown"
	case c.Empty:
		return "empty"
	case c.Tip == "":
		return "unknown"
	case c.Base == "":
		if policy.Initial == "never" {
			return "first_pending"
		}
		return "unknown"
	case c.Base == c.Tip:
		return "current"
	case c.Ahead:
		if c.Files == 0 {
			return "equivalent"
		}
		return "pending"
	case c.Behind:
		return "ref_behind"
	case c.Complete:
		return "diverged"
	default:
		return "unknown"
	}
}
