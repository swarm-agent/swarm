// Package standin plays the services with a plain API, on this computer. Each has a place
// of its own, such as /openrouter, where it speaks its protocol as its documentation gives
// it: see completions.go for one. It follows a script, and is no proof for the real ones.
package standin

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"swarm/internal/prices"
	"swarm/internal/provider"
)

// Turn is one answer of a model, in no protocol.
type Turn struct {
	Think string `json:"think,omitempty"`
	Text  string `json:"text,omitempty"`
	Calls []Call `json:"calls,omitempty"`
	Fault Fault  `json:"fault,omitempty"`
	Times int    `json:"times,omitempty"` // how often the fault comes before the turn is good; 0 is always
}

type Call struct {
	Name  string         `json:"name"`
	Input map[string]any `json:"input"`
}

type Fault string

const (
	Unpaid  Fault = "unpaid"  // no money left
	Limit   Fault = "limit"   // too much for now; it ends in 12 seconds
	Busy    Fault = "busy"    // before the answer
	Trouble Fault = "trouble" // an error in the middle of the answer
	Break   Fault = "break"   // the connection is cut in the middle
	Garbled Fault = "garbled" // the input of a call is broken JSON
	Full    Fault = "full"    // the conversation is too long
	Cut     Fault = "cut"     // the answer reaches the length limit
	Refused Fault = "refused" // a filter does not let it through

	Blind Fault = "blind" // it takes no pictures, whatever the list of models says
	NoPDF Fault = "nopdf" // it takes no PDF, and does not say that this is the reason

	LateLimit Fault = "late limit" // a plan is used up in the middle of the answer
)

// LimitTime is when Limit ends.
const LimitTime = 12 * time.Second

// Plan is a message that tells the stand-in what to answer, one turn after the other.
func Plan(turns ...Turn) string {
	b, _ := json.Marshal(turns)
	return "PLAN" + string(b)
}

// Message is what a request has in it, in no protocol.
type Message struct {
	Role, Text string
	Calls      []string // their IDs
	Answers    string   // the call that this is the answer to
	Thinking   string   // that came back
	Pictures   []string // of a tool or the person: what Sum gives for each
	PDFs       []string // of the person: all that is in each
	Media      []string // the sound and videos of the person: the name of each kind, a colon, and all that is in it
	Notes      []string // annotations of an answer that came back, by their hash
}

// Request is one that was made.
type Request struct {
	Service, Model, Effort, Talk string
	Messages                     []Message
	Size                         int64 // tokens; four bytes are one
	Bytes                        int   // of the pictures, as text
	PDFBytes                     int   // the same of the PDFs, and
	MediaBytes                   int   // of sound and videos
	Whole                        int64 // bytes of all of it
	Engine                       string
	Tools                        []string
	At                           time.Time
}

type Server struct {
	*httptest.Server
	Account *Account // who can sign in at chatgpt

	mu               sync.Mutex
	keys             map[string]string // the good key of each service
	did              map[string]int    // how often a fault came
	made             map[string]bool   // the turns that each service answered
	asked            []Request
	wrong            []string
	gave             []string // the answers of Google, that have to come back as they were
	holds            map[string]int64
	long             map[string]func(n int) Turn
	watch            func(r Request)
	answers          func(r Request) Turn
	blind            map[string]bool // services that take no pictures after all
	noPDF            map[string]bool // those that take no PDF, sound or video
	mute             bool
	paid             int
	voice            map[string]Voice // see voice.go, as the next ones
	open             map[string]int
	ended            map[string]time.Time
	texts            []string
	finalAt, askedAt time.Time
	sounds           map[string][]*[]byte
	warm             map[string]bool // the connections that were opened before they were needed
	wishes           []string
	previews         int              // voices that ElevenLabs made from words
	makes, saves     int              // requests for that, see Tried
	saved            []provider.Voice // those of them that are in the account
	ready            int              // requests that came over one of them
}

// places are the services; a new protocol adds its own.
var places = map[string]func(s *Server, service string, w http.ResponseWriter, r *http.Request){
	"openrouter": completions,
	"fireworks":  completions,
	"google":     interactions,
	"openai":     responses,
	"chatgpt":    responses,
	"elevenlabs": elevenlabs,
	"played":     voiced,
	"played-too": voiced,
}

// Start needs a key for each service that is to be there.
func Start(keys map[string]string) *Server {
	s := &Server{Account: newAccount(), keys: keys, did: map[string]int{}, made: map[string]bool{}, warm: map[string]bool{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		s.mu.Lock()
		if r.Method == "HEAD" && r.URL.Path == "/" {
			if len(r.Header["Authorization"])+len(r.Header["X-Goog-Api-Key"])+len(r.Header["Xi-Api-Key"]) > 0 {
				s.wrong = append(s.wrong, "a key was sent only to open a connection")
			}
			s.warm[r.RemoteAddr] = true
		} else if r.Method == "POST" && s.warm[r.RemoteAddr] {
			s.ready++
		}
		s.mu.Unlock()
		play := places[name]
		if play == nil {
			http.NotFound(w, r)
			return
		}
		r.URL.Path = "/" + rest
		play(s, name, w, r)
	}))
	return s
}

// Ready is how many requests came over a connection that was opened before.
func (s *Server) Ready() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ready
}

// Key is the one that a service takes now, and Take gives it another.
func (s *Server) Key(service string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keys[service]
}

func (s *Server) Take(service, key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[service] = key
}

// Wrong notes that Swarm did not keep to the protocol.
func (s *Server) Wrong(f string, a ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wrong = append(s.wrong, fmt.Sprintf(f, a...))
}

// Seen gives all requests so far, and what was wrong with them.
func (s *Server) Seen() ([]Request, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.asked), slices.Clone(s.wrong)
}

// Think is what the model thinks before a turn, so that it can be known again.
func Think(n int) string { return fmt.Sprintf("I think about turn %d. ", n) }

// Hold is how many tokens a model, with its service in front, takes before it says that the conversation is too long. It
// then also says how many there were. Without that it takes everything.
func (s *Server) Hold(model string, tokens int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.holds == nil {
		s.holds = map[string]int64{}
	}
	s.holds[model] = tokens
}

// Long is a plan that is too long for a message: one with "LONG:name." in it follows it.
func (s *Server) Long(name string, turn func(n int) Turn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.long == nil {
		s.long = map[string]func(int) Turn{}
	}
	s.long[name] = turn
}

// Blind makes services refuse every request with a picture. It has to be called before the first one.
func (s *Server) Blind(services ...string) {
	s.blind = map[string]bool{}
	for _, name := range services {
		s.blind[name] = true
	}
}

// NoPDF makes services refuse every request with a PDF, sound or a video, until it is called without one.
func (s *Server) NoPDF(services ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noPDF = map[string]bool{}
	for _, name := range services {
		s.noPDF[name] = true
	}
}

// Read is how often OpenRouter read a PDF for money. With mute it does not give back what it read.
func (s *Server) Read(mute bool) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mute = mute
	return s.paid
}

// shown are all pictures that came to a stand-in in this program, by what Sum gives for each.
var shown sync.Map

// Picture is one that came in a request, by what Message.Pictures has for it.
func Picture(sum string) []byte {
	b, _ := shown.Load(sum)
	picture, _ := b.([]byte)
	return picture
}

// Watch is called with each request before it is answered.
func (s *Server) Watch(f func(r Request)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.watch = f
}

// Answers says what to answer where no message has a plan, as when the app writes them.
func (s *Server) Answers(f func(r Request) Turn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers = f
}

// read is what a request counts as.
func (s *Server) read(r Request) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.holds[r.Service+"/"+r.Model] == 0 {
		return 1000
	}
	return r.Size
}

var (
	longs = regexp.MustCompile(`LONG:(\w+)\.`)
	dones = regexp.MustCompile(`DONE=(\d+)`)
	Facts = regexp.MustCompile(`(ASKED|DECIDED|OPEN)-\w+`)
)

// Notes says whether a request wants notes of a conversation that became too long.
func (r Request) Notes() bool {
	n := len(r.Messages) // the rules for it can be one more, before
	return n > 0 && n <= 2 && strings.HasSuffix(r.Messages[n-1].Text, " words.") && strings.Contains(r.Messages[n-1].Text, "\n\nThis is the end of the part. Write the notes now, ")
}

// notes are those of a careful model: all facts that it was given, and how many turns there were.
func notes(text string) string {
	done := strings.Count(text, "[The agent]\n")
	if m := dones.FindStringSubmatch(text); m != nil {
		n, _ := strconv.Atoi(m[1])
		done += n
	}
	facts := Facts.FindAllString(text, -1)
	slices.Sort(facts)
	return fmt.Sprintf("DONE=%d\n%s", done, strings.Join(slices.Compact(facts), " "))
}

// Sum is a picture in short: its size, and what is in it.
func Sum(b []byte) string {
	how, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return "broken"
	}
	return fmt.Sprintf("%dx%d-%x", how.Width, how.Height, sha256.Sum256(b))
}

// picture notes one that came in the answer of a tool or in a message of the person. In a request it counts by its pixels and not by its bytes.
func (s *Server) picture(ask *Request, to *Message, kind, data string) {
	b, err := base64.StdEncoding.DecodeString(data)
	how, bad := png.DecodeConfig(bytes.NewReader(b))
	if err != nil || bad != nil || kind != "image/png" {
		s.Wrong("%s: a picture of the kind %q cannot be read", ask.Service, kind)
		return
	}
	if to.Role != "tool" && to.Role != "user" {
		s.Wrong("%s: a picture is in a message of the role %s", ask.Service, to.Role)
	}
	if !prices.List()[map[string]string{"chatgpt": "openai"}[ask.Service]+strings.TrimPrefix(ask.Service, "chatgpt")].Models[ask.Model].Pictures {
		s.Wrong("%s: %s got a picture and takes none", ask.Service, ask.Model)
	}
	tokens := (how.Width + 27) / 28 * ((how.Height + 27) / 28)
	switch ask.Service {
	case "google":
		tokens = 1120
	case "openai", "chatgpt":
		tokens = (how.Width + 31) / 32 * ((how.Height + 31) / 32) * 12 / 10
	}
	sum := Sum(b)
	to.Pictures = append(to.Pictures, sum)
	shown.Store(sum, b)
	ask.Size += int64(tokens - len(data)/4)
	ask.Bytes += len(data)
}

// pdf notes one in a message of the person. In a request it counts as 1,000 tokens.
func (s *Server) pdf(ask *Request, to *Message, name, url string) {
	data, ok := strings.CutPrefix(url, "data:application/pdf;base64,")
	b, err := base64.StdEncoding.DecodeString(data)
	if !ok || err != nil || name == "" || !bytes.HasPrefix(b, []byte("%PDF-")) {
		s.Wrong("%s: the PDF %q cannot be read", ask.Service, name)
		return
	}
	m := prices.List()[ask.Service].Models[ask.Model]
	if to.Role != "user" || !m.PDF && !m.PDFText {
		s.Wrong("%s: %s got a PDF in a message of the role %s, and takes it %v", ask.Service, ask.Model, to.Role, m.PDF || m.PDFText)
	}
	to.PDFs = append(to.PDFs, string(b))
	ask.Size += int64(1000 - len(data)/4)
	ask.PDFBytes += len(data)
}

// medias are the names that each service has for sound and video, by its documentation: see plain.Media for the pages.
var medias = map[string][]string{
	"google": {"audio/wav", "audio/mp3", "audio/aiff", "audio/aac", "audio/ogg", "audio/flac", "audio/mpeg", "audio/m4a", "audio/opus", "audio/webm",
		"video/mp4", "video/mpeg", "video/mpg", "video/mov", "video/avi", "video/x-flv", "video/webm", "video/wmv", "video/3gpp"},
	"openai":     {"audio/wav", "audio/mpeg", "audio/mp4", "audio/webm", "audio/ogg"},
	"openrouter": {"audio/wav", "audio/mp3", "audio/aiff", "audio/aac", "audio/ogg", "audio/flac", "audio/m4a", "video/mp4", "video/mpeg", "video/mov", "video/webm"},
}

// media notes sound or a video in a message of the person. In a request it counts as 1,000 tokens.
func (s *Server) media(ask *Request, to *Message, what, kind, data string) {
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil || len(b) == 0 || !strings.HasPrefix(kind, what+"/") || !slices.Contains(medias[ask.Service], kind) {
		s.Wrong("%s: %s of the kind %q cannot be read", ask.Service, what, kind)
		return
	}
	m := prices.List()[ask.Service].Models[ask.Model]
	if to.Role != "user" || what == "audio" && !m.Audio || what == "video" && !m.Video {
		s.Wrong("%s: %s got %s in a message of the role %s", ask.Service, ask.Model, kind, to.Role)
	}
	to.Media = append(to.Media, kind+":"+string(b))
	ask.Size += int64(1000 - len(data)/4)
	ask.MediaBytes += len(data)
}

// What a request with sound or a video says that it read of them, of the 1,000 tokens of every request, and how much of the sound was cached.
const (
	AudioTokens = 300
	AudioCached = 100
	VideoTokens = 200
)

// heard is how many of the tokens were sound and video.
func (r Request) heard() (audio, cached, video int) {
	for _, m := range r.Messages {
		for _, one := range m.Media {
			if strings.HasPrefix(one, "audio/") {
				audio, cached = AudioTokens, AudioCached
			} else {
				video = VideoTokens
			}
		}
	}
	return
}

// url is picture for one that is in an address.
func (s *Server) url(ask *Request, to *Message, url string) {
	kind, data, ok := strings.Cut(strings.TrimPrefix(url, "data:"), ";base64,")
	if !ok {
		s.Wrong("%s: the address of a picture is not right: %.40s", ask.Service, url)
		return
	}
	s.picture(ask, to, kind, data)
}

// Next says what to answer: the turn of the last plan that is due. It checks what holds
// in every protocol: each call has its answer, and the thinking came back as it was, but not to another service.
func (s *Server) Next(r Request) Turn {
	r.At = time.Now()
	s.mu.Lock()
	s.asked = append(s.asked, r)
	made := maps.Clone(s.made)
	holds, watch, answers := s.holds[r.Service+"/"+r.Model], s.watch, s.answers
	s.mu.Unlock()
	if watch != nil {
		watch(r)
	}
	if r.Service == "google" && r.Whole > 20_000_000 {
		s.Wrong("google: a request has %d bytes", r.Whole)
	}
	s.mu.Lock()
	none := s.noPDF[r.Service]
	s.mu.Unlock()
	if none && r.PDFBytes+r.MediaBytes > 0 {
		return Turn{Fault: NoPDF}
	}
	if holds > 0 && r.Size > holds {
		return Turn{Fault: Full}
	}
	if s.blind[r.Service] && r.Bytes > 0 {
		return Turn{Fault: Blind}
	}
	if r.Notes() {
		return Turn{Text: notes(r.Messages[len(r.Messages)-1].Text)}
	}
	var plan []Turn
	long := ""
	text, n := "", 0
	open := map[string]bool{}
	for _, m := range r.Messages {
		if len(open) > 0 && m.Answers == "" {
			s.Wrong("%s: calls have no answer before the next message", r.Service)
			clear(open)
		}
		if m.Answers != "" {
			if !open[m.Answers] {
				s.Wrong("%s: there is an answer to the call %q, which was not made", r.Service, m.Answers)
			}
			delete(open, m.Answers)
		}
		for _, id := range m.Calls {
			open[id] = true
		}
		if _, p, ok := strings.Cut(m.Text, "PLAN["); ok && m.Role == "user" {
			plan, text, n = nil, p, 0
			json.NewDecoder(strings.NewReader("[" + p)).Decode(&plan)
		}
		if name := longs.FindStringSubmatch(m.Text); name != nil && m.Role == "user" && name[1] != long {
			long, n = name[1], 0
		}
		if done := dones.FindStringSubmatch(m.Text); done != nil && m.Role == "user" { // what notes stand for
			n, _ = strconv.Atoi(done[1])
		}
		if m.Role == "assistant" {
			if n < len(plan) && plan[n].Think != "" && len(m.Calls) > 0 {
				want := ""
				if made[fmt.Sprint(r.Service, n, text)] {
					want = plan[n].Think
				}
				if m.Thinking != want {
					s.Wrong("%s: the thinking of turn %d came back as %q", r.Service, n, m.Thinking)
				}
			}
			if len(m.Notes) == 0 || n >= len(plan) || m.Text == plan[n].Text { // else Swarm made it to give back what was read
				n++
			}
		}
	}
	if len(open) > 0 {
		s.Wrong("%s: calls have no answer at the end", r.Service)
	}
	if long != "" && plan == nil {
		s.mu.Lock()
		turn := s.long[long]
		s.mu.Unlock()
		return turn(n)
	}
	if plan == nil && answers != nil {
		return answers(r)
	}
	if n >= len(plan) {
		return Turn{Text: "There is nothing left to do."}
	}
	t := plan[n]
	key := fmt.Sprint(r.Service, n, text)
	s.mu.Lock()
	s.made[key] = true
	s.mu.Unlock()
	if t.Fault != "" && t.Times > 0 {
		s.mu.Lock()
		if s.did[key]++; s.did[key] > t.Times {
			t.Fault = ""
		}
		s.mu.Unlock()
	}
	return t
}

// body gives the body of a request, and notes a wrong one.
func (s *Server) body(service string, r *http.Request, into any) bool {
	b, err := io.ReadAll(r.Body)
	if err == nil {
		err = json.Unmarshal(b, into)
	}
	if err != nil {
		s.Wrong("%s: a request cannot be read: %v", service, err)
	}
	return err == nil
}

// Hang cuts the connection without an end.
func Hang() { panic(http.ErrAbortHandler) }
