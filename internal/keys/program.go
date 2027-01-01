package keys

import (
	"regexp"
	"strings"
)

// Place is where a text has something that must not be published.
type Place struct {
	What     string
	From, To int
}

// InProgram finds what Unpublishable does, and also where the end of another text stands right in front of it: a
// program has its texts side by side, with nothing in between.
func InProgram(text string) (list []Place) {
	for i, k := range kinds {
		if !k.signIn(text) {
			continue
		}
		for _, m := range packed[i].FindAllStringSubmatchIndex(text, -1) {
			if from, to := value(m); k.passes == nil || !k.passes(text[from:to], false) {
				list = append(list, Place{k.what, from, to})
			}
		}
	}
	return
}

// packed are the kinds without what has to stand around a value.
var packed = func() (list []*regexp.Regexp) {
	around := strings.NewReplacer(before, "", beforeHome, "", `\b`, "")
	for _, k := range kinds {
		list = append(list, regexp.MustCompile(around.Replace(k.is.String())))
	}
	return
}()
