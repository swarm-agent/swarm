package wire

// The kinds of files that a model could get itself. All others are KindOther.
const (
	KindPicture = "picture"
	KindPDF     = "pdf"
	KindAudio   = "audio"
	KindVideo   = "video"
	KindOther   = "other"
)

// NewFile is a file that goes with a message of the person: the original itself, or what POST /v1/attached answered.
type NewFile struct {
	Path   string `json:"path"` // a full one, on the computer of this Swarm
	From   string `json:"from,omitempty"`
	Pasted bool   `json:"pasted,omitempty"`
}

// Sent is a file in a message of the person, as it was when they sent it.
type Sent struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Type   string `json:"type"` // such as image/png
	Size   int64  `json:"size"`
	Copy   bool   `json:"copy"`   // Path is not the original
	From   string `json:"from"`   // of a copy: where the original is on the computer of the person
	Pasted bool   `json:"pasted"` // it has no original
	// Picture is what the model gets and a client shows, also if the file changes or goes later.
	Picture *Picture `json:"picture,omitempty"`
	// Why says of a picture, a PDF, sound or a video that it could not be kept, and for what reason. It goes along only as a file.
	Why string `json:"why,omitempty"`

	Kept  *Kept  `json:"-"` // what the model gets of a PDF, sound or a video, also if the file changes or goes later
	Stamp string `json:"-"` // to see whether the file changed since
	About string `json:"-"` // of Picture: how it was made
}

// Kept is a PDF, sound or a video that Swarm keeps as it was when the person sent it.
type Kept struct {
	ID    string `json:"id"` // by what is in it, so the same one is kept once
	Bytes int    `json:"bytes"`
	Pages int    `json:"pages,omitempty"` // of a PDF; 0: not known

	Seconds int `json:"seconds,omitempty"` // of sound and video; 0: not known
}
