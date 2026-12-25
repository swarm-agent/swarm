package core

import (
	"context"
	"errors"
	"strings"

	"swarm/internal/provider"
	"swarm/wire"
)

// SetKey connects a provider with a key, or with an empty one forgets it. The key goes to the
// provider only.
func (c *Core) SetKey(ctx context.Context, name, key string) (provider.Status, error) {
	p, ok := c.providers[name].(provider.Keyed)
	if !ok {
		return provider.Status{}, c.other(name, "a key")
	}
	c.settle(ctx)
	defer c.settle(ctx)
	if err := p.SetKey(ctx, key); err != nil {
		text := err.Error()
		if key != "" {
			text = strings.ReplaceAll(text, key, "[key]")
		}
		return provider.Status{}, Refused{errors.New(text)}
	}
	return c.providers.One(ctx, name), nil
}

func (c *Core) paged(name string) (provider.Paged, error) {
	p, ok := c.providers[name].(provider.Paged)
	if !ok {
		return nil, c.other(name, "a page to sign in on")
	}
	return p, nil
}

func (c *Core) other(name, what string) error {
	if c.providers[name] == nil {
		return ErrNotFound
	}
	return refuse("%s is not connected with %s", name, what)
}

// SignIn begins a sign-in on a page that leads back to a port of the person's computer.
func (c *Core) SignIn(ctx context.Context, name string, port int) (wire.SignIn, error) {
	p, err := c.paged(name)
	if err != nil {
		return wire.SignIn{}, err
	}
	if port < 1 || port > 65535 {
		return wire.SignIn{}, refuse("port has to be the one where the app waits for the browser")
	}
	in, err := p.SignIn(ctx, port)
	if err != nil {
		return in, Refused{err}
	}
	return in, nil
}

// SignedIn takes the address that the browser was sent back to.
func (c *Core) SignedIn(ctx context.Context, name, address string) (provider.Status, error) {
	p, err := c.paged(name)
	if err != nil {
		return provider.Status{}, err
	}
	c.settle(ctx)
	defer c.settle(ctx)
	if err := p.Answer(ctx, address); err != nil {
		return provider.Status{}, Refused{err}
	}
	return c.providers.One(ctx, name), nil
}

func (c *Core) SignOut(ctx context.Context, name string) (provider.Status, error) {
	p, err := c.paged(name)
	if err != nil {
		return provider.Status{}, err
	}
	c.settle(ctx)
	if err := p.SignOut(ctx); err != nil {
		return provider.Status{}, Refused{err}
	}
	return c.providers.One(ctx, name), nil
}
