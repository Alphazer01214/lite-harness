package main

import "slices"

func editSeq(facts []sessionFact) int {
	if f := latestFact(facts, factOverrides); f != nil {
		return f.Seq
	}
	return 0
}

// Session owns the log boundary. Only Prompter knows how to retain edits
// without binding a discarded message's key to a future, reused sequence.
func (o *contextOverrides) retain(boundary int) {
	o.RetiredThrough = min(o.RetiredThrough, boundary)
	for k := range o.Items {
		if sourceSeq(k) > boundary {
			delete(o.Items, k)
		}
	}
	o.Order = slices.DeleteFunc(o.Order, func(k string) bool { return sourceSeq(k) > boundary })
}
