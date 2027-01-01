package wire

// File is a file that agents and chats made, or the person, with its newest version.
type File struct {
	ID   string   `json:"id"`
	Path string   `json:"path"` // in the folder of Files, with slashes
	Tags []string `json:"tags,omitempty"`
	Its  *Its     `json:"its,omitempty"` // only in a list of the files of one session
	FileVersion
}

// Its says which versions of a file are from a session or its tasks, by their N, the oldest first.
type Its struct {
	By    []int `json:"by,omitempty"`    // for certain
	Maybe []int `json:"maybe,omitempty"` // only perhaps
}

// FileVersion is a file as it was once. What one agent did in one turn is one version, so the newest one can still be replaced under
// its number.
type FileVersion struct {
	N        int    `json:"n"`                  // 1 is the oldest
	At       int64  `json:"at"`                 // when Swarm saw it
	Modified int64  `json:"modified,omitempty"` // when it was changed, as the file itself said; missing if it was deleted
	Size     int64  `json:"size"`
	Hash     string `json:"hash,omitempty"`    // SHA-256: two versions with the same one have the same content
	Deleted  bool   `json:"deleted,omitempty"` // it was deleted then, so there is no content
	// By is who made it, if Swarm knows that for certain: it wrote the file for them. Without it nobody knows.
	By *Maker `json:"by,omitempty"`
	// Maybe has the agents with a command that named the folder while this version came up. Each can have made it, and so can
	// anybody else.
	Maybe []Maker `json:"maybe,omitempty"`
	// Aside is how many states this version replaced that only may have been of the same agent, so they are kept beside it.
	Aside int `json:"aside,omitempty"`
}

// Maker is an agent, a thread or the companion.
type Maker struct {
	Session string `json:"session"`
	Kind    string `json:"kind,omitempty"`  // as in Session
	Title   string `json:"title,omitempty"` // as it is now
	Chat    string `json:"chat,omitempty"`  // of a task: the chat it belongs to, as in Session
}

// Of says whether this is the session, or one of its tasks.
func (m Maker) Of(session string) bool { return m.Session == session || m.Chat == session }

// FilesQuery says which files to list.
type FilesQuery struct {
	Session  string   // only what it or one of its tasks made or changed, or can have
	Paths    []string // only these, and with a slash at the end what is directly in that folder; "/" is Folder itself
	Tags     []string // a file has to have all of them
	Deleted  bool     // also those that were deleted
	Limit    int
	Before   int64 // for the next page: At and ID of the last file
	BeforeID string
}

// Files is a list of files, those that changed last first.
type Files struct {
	Seq    int64    `json:"seq"`    // follow from here
	Folder string   `json:"folder"` // where they are on the computer of this Swarm
	Tags   []TagUse `json:"tags"`   // of all files that this list can have, not only of this page or these tags
	Files  []File   `json:"files"`
	Wrong  string   `json:"wrong,omitempty"` // why some changes are not kept now
}

type TagUse struct {
	Tag   string `json:"tag"`
	Files int    `json:"files"`
}

// FileVersions is a file with its versions, the newest first.
type FileVersions struct {
	File     File          `json:"file"`
	Versions []FileVersion `json:"versions"`
}
