package client

import (
	"context"
	"net/url"

	"swarm/wire"
)

// MCPServers gives the servers with tools that the person connected.
func (c *Client) MCPServers(ctx context.Context) (s wire.MCPServers, err error) {
	err = c.call(ctx, "GET", "/mcp", nil, &s)
	return
}

func (c *Client) AddMCPServer(ctx context.Context, in wire.NewMCPServer) (s wire.MCPServer, err error) {
	err = c.call(ctx, "POST", "/mcp", in, &s)
	return
}

func (c *Client) ChangeMCPServer(ctx context.Context, id string, in wire.MCPChange) (s wire.MCPServer, err error) {
	err = c.call(ctx, "PATCH", "/mcp/"+url.PathEscape(id), in, &s)
	return
}

// TryMCPServer starts it anew.
func (c *Client) TryMCPServer(ctx context.Context, id string) (s wire.MCPServer, err error) {
	err = c.call(ctx, "POST", "/mcp/"+url.PathEscape(id)+"/try", struct{}{}, &s)
	return
}

func (c *Client) RemoveMCPServer(ctx context.Context, id string) error {
	return c.call(ctx, "DELETE", "/mcp/"+url.PathEscape(id), nil, nil)
}
