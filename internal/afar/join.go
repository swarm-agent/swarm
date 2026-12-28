package afar

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"swarm/client"
	"swarm/wire"
)

// The companion joins the Swarm on each computer, brings the news from there, and leaves when the person takes one off. What
// has to outlast a kill is saved by the core at both ends: see joined.go there.

const (
	gather   = 2 * time.Second // from the first sign on, so that several at once are one message. A question does not wait for that
	askAgain = 30 * time.Second
)

// asked is the number of a joining while it is not known whether there is one.
const asked = -1

// Companion is the one of this computer, with what is saved of its part on the others.
type Companion interface {
	Companion() string
	Called() string
	Resting() bool
	Tied(computer string) (number, packet int64, is bool)
	Tie(ctx context.Context, computer string, number, packet int64) error
	Untie(ctx context.Context, computer string) error
	Hears(ctx context.Context) (bool, error)
	Tell(ctx context.Context, computer, name string, number int64, n wire.AfarNews) (took bool, err error)
}

// Serve begins to join and to bring news. free gets something when the companion can perhaps hear some.
func (f *Far) Serve(ctx context.Context, own Companion, free <-chan struct{}) {
	f.own = own
	close(f.ready)
	for {
		select {
		case <-free:
		case <-ctx.Done():
			return
		}
		f.mu.Lock()
		for _, p := range f.all {
			p.kick()
		}
		f.mu.Unlock()
	}
}

func (p *place) kick() {
	select {
	case p.news <- struct{}{}:
	default:
	}
}

// work joins and then brings all news, until the connection ends.
func (f *Far) work(ctx context.Context, p *place, there *client.Client) {
	select {
	case <-f.ready:
	case <-ctx.Done():
		return
	}
	joined, called := false, ""
	for {
		wait := askAgain
		if name := f.own.Called(); name != called { // it joins again, only to say that
			joined, called = false, name
		}
		if !joined {
			joined = f.join(ctx, p, client.Afar{C: there})
			if !joined && f.own.Resting() { // both can have joined each other in the same moment: not again so
				wait = rand.N(askAgain)
			}
		}
		if joined && !f.bring(ctx, p, client.Afar{C: there}) {
			joined, wait = false, 0 // it has ended there: join says why
		}
		news := p.news
		if !joined {
			news = nil
		}
		select {
		case <-news:
			for over := time.After(gather); over != nil && f.own.Called() == called && !f.asks(p); {
				select {
				case <-over:
					over = nil
				case <-p.news: // the name, or more of them
				case <-ctx.Done():
					return
				}
			}
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
	}
}

// asks says whether something is asked there that the companion was not told of yet.
func (f *Far) asks(p *place) bool {
	id := f.own.Companion()
	f.mu.Lock()
	defer f.mu.Unlock()
	return p.seen != nil && slices.ContainsFunc(p.seen.asks, func(q wire.Question) bool { return q.IsWith(id) && !p.told[q.ID] })
}

func (f *Far) join(ctx context.Context, p *place, there client.Afar) bool {
	if f.own.Resting() {
		return false
	}
	ctx, over := context.WithTimeout(ctx, loads) // the companion there ends its turn first
	defer over()
	id := p.id
	number, _, is := f.own.Tied(id)
	if !is { // or nobody would know that there is something to end, if the answer gets lost
		if number = asked; f.own.Tie(ctx, id, asked, 0) != nil {
			return false
		}
	}
	j, err := there.Join(ctx, wire.Join{By: f.own.Companion(), Name: f.own.Called(), Number: max(number, 0), New: number == asked})
	no := (*client.Refused)(nil)
	old := errors.As(err, &no) && no.Code == 404
	if err != nil && !old {
		return false
	}
	if !old {
		if err := f.own.Tie(ctx, id, j.Number, j.Packet); err != nil {
			if j.Number > 0 && f.own.Resting() {
				there.Leave(ctx, wire.NewsAsked{By: f.own.Companion(), Number: j.Number, Saved: j.Packet})
			}
			return false
		}
	}
	f.mu.Lock()
	p.old, p.not, p.words = old, j.Why, j.Words
	f.mu.Unlock()
	return j.Number > 0
}

// bring gets the next news if the companion can hear them, and has them saved here before they are dropped there. It is false
// if the joining is over.
func (f *Far) bring(ctx context.Context, p *place, there client.Afar) bool {
	for {
		if yes, err := f.own.Hears(ctx); err != nil || !yes {
			return true
		}
		number, saved, _ := f.own.Tied(p.id)
		f.passLeft(ctx, p, there, wire.Afar{By: f.own.Companion(), Number: number, News: saved})
		ask := func(saved int64, next bool) (wire.AfarNews, error) {
			ctx, over := context.WithTimeout(ctx, answers)
			defer over()
			return there.News(ctx, wire.NewsAsked{By: f.own.Companion(), Number: number, Saved: saved, Next: next})
		}
		n, err := ask(saved, true)
		if no := (*client.Refused)(nil); errors.As(err, &no) {
			return false
		}
		if err != nil || n.Packet == 0 {
			return true
		}
		f.mu.Lock()
		name := p.look.Name
		f.mu.Unlock()
		if took, err := f.own.Tell(ctx, p.id, name, number, n); err != nil || !took {
			return true
		}
		f.mu.Lock()
		if p.seen != nil {
			for _, q := range p.seen.asks {
				if strings.Contains(n.Text, q.ID) {
					p.told[q.ID] = true
				}
			}
		}
		f.mu.Unlock()
		ask(n.Packet, false) // if this gets lost, the next question says it
	}
}

// passLeft passes on what the companion was told of and neither answered nor passed on, now that its turn is over. If this gets
// lost, the Swarm there does it later: see passHeld in core.
func (f *Far) passLeft(ctx context.Context, p *place, there client.Afar, a wire.Afar) {
	var left []string
	f.mu.Lock()
	if p.seen != nil {
		for _, q := range p.seen.asks {
			if p.told[q.ID] && q.IsWith(a.By) {
				left = append(left, q.ID)
			}
		}
	}
	clear(p.told)
	f.mu.Unlock()
	for _, id := range left {
		in, over := context.WithTimeout(ctx, answers)
		there.Pass(in, id, a)
		over()
	}
}

// leave tells a computer that the person took it off, as soon as it answers. there is nil while it does not.
func (f *Far) leave(ctx context.Context, id string, there *client.Client) {
	select {
	case <-f.ready:
	case <-ctx.Done():
		return
	}
	for {
		number, saved, _ := f.own.Tied(id)
		told := number == 0
		if !told && there != nil {
			in, over := context.WithTimeout(ctx, answers)
			err := client.Afar{C: there}.Leave(in, wire.NewsAsked{By: f.own.Companion(), Number: max(number, 0), Saved: saved})
			over()
			no := (*client.Refused)(nil)
			told = err == nil || errors.As(err, &no) && no.Code == 404 && strings.HasPrefix(no.Reason, "POST ")
		}
		if told && f.own.Untie(ctx, id) == nil && f.h.Forget(id) == nil || there == nil {
			return
		}
		select {
		case <-time.After(again):
		case <-ctx.Done():
			return
		}
	}
}
