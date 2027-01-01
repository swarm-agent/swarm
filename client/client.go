// Package client talks to a Swarm on the same computer.
package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"swarm/wire"
)

// Socket is where the Swarm of a folder listens.
func Socket(dir string) string { return filepath.Join(dir, "swarm.sock") }

type Client struct{ http http.Client }

func New(dir string) *Client {
	return &Client{http.Client{Transport: &http.Transport{
		MaxIdleConnsPerHost: 16,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", Socket(dir))
		},
	}}}
}

// Over is a client for the Swarm at the end of another way, such as one on another computer.
func Over(to http.RoundTripper) *Client { return &Client{http.Client{Transport: to}} }

// Refused means Swarm answered and said no. Any other error means it is not
// known whether the request was done: send it again with the same key.
type Refused struct {
	Code   int
	Reason string
}

func (r *Refused) Error() string { return r.Reason }

func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://swarm/v1"+path, body)
	if err != nil {
		return err
	}
	return c.do(req, out)
}

func (c *Client) do(req *http.Request, out any) error {
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode != 200 {
		var e struct{ Error string }
		if json.Unmarshal(b, &e) != nil || res.StatusCode >= 500 {
			return fmt.Errorf("%s %s: %s %s", req.Method, strings.TrimPrefix(req.URL.RequestURI(), "/v1"), res.Status, e.Error)
		}
		return &Refused{res.StatusCode, e.Error}
	}
	if out == nil {
		return nil
	}
	if raw, ok := out.(*[]byte); ok {
		*raw = b
		return nil
	}
	return json.Unmarshal(b, out)
}

// Attach gives Swarm a file that it cannot reach by itself, to send it with a message. from is where the original is, and empty
// for something pasted.
func (c *Client) Attach(ctx context.Context, name, from string, file io.Reader) (f wire.Sent, err error) {
	q := url.Values{"name": {name}, "from": {from}}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://swarm/v1/attached?"+q.Encode(), file)
	if err != nil {
		return f, err
	}
	return f, c.do(req, &f)
}

// Picture gives the PNG of one that a tool answered with, or that was sent.
func (c *Client) Picture(ctx context.Context, id string) (png []byte, err error) {
	err = c.call(ctx, "GET", "/pictures/"+url.PathEscape(id), nil, &png)
	return
}

func (c *Client) Status(ctx context.Context) (s wire.Status, err error) {
	err = c.call(ctx, "GET", "/status", nil, &s)
	return
}

// Sessions lists sessions, newest first. Follow from seq to keep the list right.
func (c *Client) Sessions(ctx context.Context, limit int) (list []wire.Session, seq int64, err error) {
	var out struct {
		Seq      int64
		Sessions []wire.Session
	}
	err = c.call(ctx, "GET", "/sessions?limit="+strconv.Itoa(limit), nil, &out)
	return out.Sessions, out.Seq, err
}

func (c *Client) Create(ctx context.Context, in wire.NewSession) (s wire.Session, err error) {
	err = c.call(ctx, "POST", "/sessions", in, &s)
	return
}

// SetKey connects a provider with a key, or with an empty one forgets it.
func (c *Client) SetKey(ctx context.Context, provider, key string) (out wire.Provider, err error) {
	path := "/providers/" + url.PathEscape(provider) + "/key"
	if key == "" {
		err = c.call(ctx, "DELETE", path, nil, &out)
	} else {
		err = c.call(ctx, "PUT", path, map[string]string{"key": key}, &out)
	}
	return
}

// SignIn begins a sign-in on a page that leads back to a port of this computer.
func (c *Client) SignIn(ctx context.Context, provider string, port int) (out wire.SignIn, err error) {
	err = c.call(ctx, "POST", "/providers/"+url.PathEscape(provider)+"/signin", map[string]int{"port": port}, &out)
	return
}

// SignedIn hands over the address that the browser was sent back to.
func (c *Client) SignedIn(ctx context.Context, provider, address string) (out wire.Provider, err error) {
	err = c.call(ctx, "PUT", "/providers/"+url.PathEscape(provider)+"/signin", map[string]string{"address": address}, &out)
	return
}

func (c *Client) SignOut(ctx context.Context, provider string) (out wire.Provider, err error) {
	err = c.call(ctx, "DELETE", "/providers/"+url.PathEscape(provider)+"/signin", nil, &out)
	return
}

// Computer says how busy the computer is that Swarm runs on.
func (c *Client) Computer(ctx context.Context) (out wire.Computer, err error) {
	err = c.call(ctx, "GET", "/computer", nil, &out)
	return
}

// Folders lists the repositories on Swarm's computer that could become projects.
func (c *Client) Folders(ctx context.Context) (out wire.Folders, err error) {
	err = c.call(ctx, "GET", "/folders", nil, &out)
	return
}

// Providers says which providers and models can be used now.
func (c *Client) Providers(ctx context.Context) (map[string]wire.Provider, error) {
	var out struct{ Providers map[string]wire.Provider }
	err := c.call(ctx, "GET", "/providers", nil, &out)
	return out.Providers, err
}

func (c *Client) Session(ctx context.Context, id string) (s wire.Session, err error) {
	err = c.call(ctx, "GET", "/sessions/"+url.PathEscape(id), nil, &s)
	return
}

// SetModel chooses the model and effort for a session's next step.
func (c *Client) SetModel(ctx context.Context, id string, in wire.Agent) (s wire.Session, err error) {
	err = c.call(ctx, "PUT", "/sessions/"+url.PathEscape(id)+"/model", in, &s)
	return
}

func (c *Client) Send(ctx context.Context, session, key, text string) (m wire.Message, err error) {
	return c.Tell(ctx, session, wire.NewMessage{Key: key, Text: text})
}

// Say is Send for what the person said to a chat, and hears the answer to.
func (c *Client) Say(ctx context.Context, session, key, text string) (m wire.Message, err error) {
	return c.Tell(ctx, session, wire.NewMessage{Key: key, Text: text, Spoken: true})
}

// Tell is Send with all that there is to say about a message.
func (c *Client) Tell(ctx context.Context, session string, body wire.NewMessage) (m wire.Message, err error) {
	err = c.call(ctx, "POST", "/sessions/"+url.PathEscape(session)+"/messages", body, &m)
	return
}

func (c *Client) Stop(ctx context.Context, session string) (s wire.Session, err error) {
	err = c.call(ctx, "POST", "/sessions/"+url.PathEscape(session)+"/stop", nil, &s)
	return
}

// StopAll stops a chat with all of its tasks, or without a chat everything, also
// automations. It says how many worked.
func (c *Client) StopAll(ctx context.Context, chat string) (int, error) {
	var out struct{ Stopped int }
	err := c.call(ctx, "POST", "/stop", map[string]string{"chat": chat}, &out)
	return out.Stopped, err
}

// Answer allows the command that a session waits with, or refuses it.
func (c *Client) Answer(ctx context.Context, session, call string, allow bool) (s wire.Session, err error) {
	err = c.call(ctx, "POST", "/sessions/"+url.PathEscape(session)+"/answer", wire.Answer{Call: call, Allow: allow}, &s)
	return
}

// Shown says that the person is about to see this command, and gives the code by which they can allow it.
func (c *Client) Shown(ctx context.Context, session string, a wire.Ask) (code string, err error) {
	var out struct{ Code string }
	err = c.call(ctx, "POST", "/sessions/"+url.PathEscape(session)+"/shown", wire.Shown{Call: a.Call, Command: a.Command}, &out)
	return out.Code, err
}

// AllowShown allows the command that was shown with this code, and no other one.
func (c *Client) AllowShown(ctx context.Context, session, code string) error {
	return c.call(ctx, "POST", "/sessions/"+url.PathEscape(session)+"/answer", wire.Answer{Allow: true, Code: code}, nil)
}

func (c *Client) Messages(ctx context.Context, session string, after, limit int) ([]wire.Message, error) {
	var out struct{ Messages []wire.Message }
	err := c.call(ctx, "GET", fmt.Sprintf("/sessions/%s/messages?after=%d&limit=%d", url.PathEscape(session), after, limit), nil, &out)
	return out.Messages, err
}

// Search finds chats by their title and by what was said in them.
func (c *Client) Search(ctx context.Context, text string) (f wire.Found, err error) {
	err = c.call(ctx, "GET", "/threads/search?"+url.Values{"text": {text}}.Encode(), nil, &f)
	return
}

// Settings loads all settings into a list of wire.Setting or of something like it.
func (c *Client) Settings(ctx context.Context, into any) error {
	out := struct{ Settings any }{into}
	return c.call(ctx, "GET", "/settings", nil, &out)
}

func (c *Client) Set(ctx context.Context, key string, value any) error {
	return c.call(ctx, "PUT", "/settings/"+url.PathEscape(key), value, nil)
}

// Update lets a ready-built Swarm go over to a newer release, or look for one at once if version is empty.
func (c *Client) Update(ctx context.Context, version string) error {
	return c.call(ctx, "POST", "/update", wire.ReleaseWanted{Version: version}, nil)
}

// Usage gives the totals of all steps, split by one or more words with commas.
func (c *Client) Usage(ctx context.Context, by string) ([]wire.Usage, error) {
	list, _, err := c.Totals(ctx, wire.UsageQuery{By: strings.Split(by, ",")})
	return list, err
}

// Totals adds up steps. To keep the totals right, follow from seq and add each step.
func (c *Client) Totals(ctx context.Context, q wire.UsageQuery) (list []wire.Usage, seq int64, err error) {
	v := url.Values{"since": {strconv.FormatInt(q.Since, 10)}, "by": {strings.Join(q.By, ",")}, "session": {q.Session}, "project": {q.Project}, "chat": {q.Chat}}
	var out struct {
		Seq   int64
		Usage []wire.Usage
	}
	err = c.call(ctx, "GET", "/usage?"+v.Encode(), nil, &out)
	return out.Usage, out.Seq, err
}

// Steps lists the finished steps of a session with a number above after.
func (c *Client) Steps(ctx context.Context, session string, after, limit int) ([]wire.Step, error) {
	var out struct{ Steps []wire.Step }
	err := c.call(ctx, "GET", fmt.Sprintf("/sessions/%s/steps?after=%d&limit=%d", url.PathEscape(session), after, limit), nil, &out)
	return out.Steps, err
}

// Shortened lists where the conversation of a session was made shorter for the model.
func (c *Client) Shortened(ctx context.Context, session string) ([]wire.Shortened, error) {
	var out struct{ Shortened []wire.Shortened }
	err := c.call(ctx, "GET", "/sessions/"+url.PathEscape(session)+"/shortened", nil, &out)
	return out.Shortened, err
}

// Prices is the price list, by seller.
func (c *Client) Prices(ctx context.Context) (map[string]wire.Seller, error) {
	var out struct{ Sellers map[string]wire.Seller }
	err := c.call(ctx, "GET", "/prices", nil, &out)
	return out.Sellers, err
}

// Voice says who would hear and who would speak now, or why nobody can.
func (c *Client) Voice(ctx context.Context) (hear, speak wire.VoiceState, err error) {
	var out struct{ Hear, Speak wire.VoiceState }
	err = c.call(ctx, "GET", "/voice", nil, &out)
	return out.Hear, out.Speak, err
}

// Hear sends sound while it comes, and calls f with every line of the answer. The first one has the rate
// that the sound has to have: wait for it before sound gives anything. To hang up, end ctx.
func (c *Client) Hear(ctx context.Context, sound io.Reader, f func(wire.VoiceNews) error) error {
	return c.voice(ctx, "/hear", sound, f)
}

// HearTurns is Hear for who knows when the person has finished: sound gives what Frame makes.
func (c *Client) HearTurns(ctx context.Context, sound io.Reader, f func(wire.VoiceNews) error) error {
	return c.voice(ctx, "/hear?turns=true", sound, f)
}

// Frame is a piece of sound for HearTurns. An empty one says that the person has finished for now.
func Frame(pcm []byte) []byte {
	return append(binary.LittleEndian.AppendUint32(nil, uint32(len(pcm))), pcm...)
}

// Speak sends a text, which can still grow, and calls f with the rate and then with the sound.
func (c *Client) Speak(ctx context.Context, text io.Reader, f func(wire.VoiceNews) error) error {
	return c.voice(ctx, "/speak", text, f)
}

// VoiceFailed is what Swarm says when hearing or speaking did not work.
type VoiceFailed struct{ wire.VoiceError }

func (e *VoiceFailed) Error() string { return e.VoiceError.Error }

func (c *Client) voice(ctx context.Context, path string, in io.Reader, f func(wire.VoiceNews) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", "http://swarm/v1"+path, in)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	d := json.NewDecoder(res.Body)
	for {
		var n wire.VoiceNews
		if err := d.Decode(&n); err != nil {
			return fmt.Errorf("the connection ended too early: %w", err)
		}
		if n.VoiceError != nil {
			return &VoiceFailed{*n.VoiceError}
		}
		if err := f(n); err != nil || n.End != "" {
			return err
		}
	}
}

// Follow calls f with every update after an event, until the connection ends.
// Start at -1 to get only what happens from now on. text is "all", "none" or
// session IDs with commas. To go on after an error, follow from the last event
// f was given.
func (c *Client) Follow(ctx context.Context, after int64, text string, f func(wire.Frame, int64) error) error {
	return c.follow(ctx, after, url.Values{"text": {text}}, f)
}

func (c *Client) follow(ctx context.Context, after int64, q url.Values, f func(wire.Frame, int64) error) error {
	if after >= 0 {
		q.Set("after", strconv.FormatInt(after, 10))
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "http://swarm/v1/events?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errors.New(res.Status)
	}
	var id int64 = after
	r := bufio.NewReaderSize(res.Body, 64<<10)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return err
		}
		if n, ok := bytes.CutPrefix(line, []byte("id: ")); ok {
			if id, err = strconv.ParseInt(string(bytes.TrimSpace(n)), 10, 64); err != nil {
				return err
			}
		} else if data, ok := bytes.CutPrefix(line, []byte("data: ")); ok {
			var fr wire.Frame
			if err := json.Unmarshal(data, &fr); err != nil {
				return err
			}
			if err := f(fr, id); err != nil {
				return err
			}
		}
	}
}
