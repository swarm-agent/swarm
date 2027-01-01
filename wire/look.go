package wire

// Look is how the app looks.
type Look struct {
	Theme string  `json:"theme"` // the ID of a ready one or of one in Own
	Font  string  `json:"font"`  // "": as the theme has it, or one of the next two
	Own   []Theme `json:"own"`   // themes of the person's own
}

const (
	Lato      = "lato"
	JetBrains = "jetbrains"
)

// Theme has the colors that all others of it are made from, as "#rrggbb". The app corrects those that cannot be read.
type Theme struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	BG     string `json:"bg"`
	Text   string `json:"text"`
	Accent string `json:"accent"`
}

// KeptLook is the look that Swarm keeps.
type KeptLook struct {
	Seq  int64 `json:"seq"`  // follow from here
	Look *Look `json:"look"` // null: none was kept yet, so a client hands over what it has
}
