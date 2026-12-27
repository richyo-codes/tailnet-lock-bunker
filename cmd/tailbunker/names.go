package main

import (
	"fmt"
	"math/rand/v2"
)

var adjectives = []string{
	"amber", "arctic", "bright", "calm", "clear", "cobalt", "coral", "crimson",
	"early", "frosty", "gentle", "golden", "hidden", "indigo", "jade", "lunar",
	"misty", "northern", "opal", "quiet", "rapid", "silent", "silver", "solar",
	"steady", "still", "sunny", "swift", "vivid", "warm", "wild", "winter",
}

var nouns = []string{
	"badger", "beacon", "birch", "bison", "brook", "cedar", "comet", "crane",
	"dune", "falcon", "fern", "fox", "glade", "grove", "harbor", "heron",
	"island", "lake", "lynx", "maple", "meadow", "moon", "otter", "owl",
	"peak", "pine", "raven", "reef", "ridge", "river", "spruce", "valley",
}

func suggestName() string {
	return fmt.Sprintf("%s-%s-%03d", adjectives[rand.IntN(len(adjectives))],
		nouns[rand.IntN(len(nouns))], rand.IntN(1000))
}

type nameHistory struct {
	names []string
	index int
}

func (m *model) chooseName(direction int) {
	h := &m.suggestions
	h.names[h.index] = m.input.Value()
	h.index = max(0, h.index+direction)
	if h.index == len(h.names) {
		name := suggestName()
		for name == m.input.Value() {
			name = suggestName()
		}
		h.names = append(h.names, name)
	}
	m.input.SetValue(h.names[h.index])
	m.input.CursorEnd()
	m.notice = ""
}
