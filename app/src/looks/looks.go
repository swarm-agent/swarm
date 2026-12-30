// Package looks has the ready characters of the companion. Every text in this folder is one of them, and the app draws them.
package looks

import (
	"embed"
	"strings"
	"sync"
)

// Pip is worn until another one is chosen.
//
//go:embed pip.txt
var Pip string

//go:embed *.txt
var files embed.FS

// Look is a ready character.
type Look struct {
	Name string
	Like string // what it looks like, in a few words
	Text string // the whole design
}

// bodies are the shapes that Swarm has, in words. One with a shape of its own says what it is in its line about.
var bodies = map[string]string{"swarm": "a ball of small cubes", "drop": "a drop", "bot": "a robot", "flame": "a flame"}

// All gives every ready character, in the order of their files.
var All = sync.OnceValue(func() (all []Look) {
	list, err := files.ReadDir(".")
	if err != nil {
		panic(err) // they are part of the program
	}
	for _, f := range list {
		text, err := files.ReadFile(f.Name())
		if err != nil {
			panic(err)
		}
		all = append(all, read(string(text)))
	}
	return all
})

func read(text string) Look {
	is := map[string]string{}
	for l := range strings.Lines(text) {
		key, value, _ := strings.Cut(l, ":")
		if key = strings.TrimSpace(key); key == "shape" {
			break // all after it is the function
		}
		is[key] = strings.TrimSpace(value)
	}
	like := is["about"]
	if like == "" {
		like = bodies[is["body"]] + ", " + is["finish"]
	}
	if h := is["headwear"]; h != "" && h != "nothing" {
		like += ", with " + h
	}
	return Look{is["name"], like + ", in " + is["color"] + " and " + is["light"], text}
}
