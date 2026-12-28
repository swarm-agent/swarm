package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"swarm/wire"
)

// Files lists files that agents and chats made, those that changed last first. Follow from Seq to keep the list right.
func (c *Client) Files(ctx context.Context, q wire.FilesQuery) (out wire.Files, err error) {
	v := url.Values{"tag": q.Tags}
	if q.Deleted {
		v.Set("deleted", "true")
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.Before > 0 {
		v.Set("before", strconv.FormatInt(q.Before, 10))
		v.Set("before_id", q.BeforeID)
	}
	err = c.call(ctx, "GET", "/files?"+v.Encode(), nil, &out)
	return
}

// FileVersions gives a file with its versions, the newest first. For older ones give the lowest number so far as before, else 0.
func (c *Client) FileVersions(ctx context.Context, id string, before int) (out wire.FileVersions, err error) {
	err = c.call(ctx, "GET", "/files/"+url.PathEscape(id)+"?before="+strconv.Itoa(before), nil, &out)
	return
}

// FileContent opens the content of a version. It can be large. Close it.
func (c *Client) FileContent(ctx context.Context, id string, n int) (io.ReadCloser, error) {
	return c.content(ctx, fmt.Sprintf("/files/%s/versions/%d", url.PathEscape(id), n))
}

// FileAside opens one of the states that are kept beside a version, from 1 to its Aside. The first is the oldest.
func (c *Client) FileAside(ctx context.Context, id string, n, nth int) (io.ReadCloser, error) {
	return c.content(ctx, fmt.Sprintf("/files/%s/versions/%d?aside=%d", url.PathEscape(id), n, nth))
}

func (c *Client) content(ctx context.Context, path string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://swarm/v1"+path, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == 200 {
		return res.Body, nil
	}
	defer res.Body.Close()
	var e struct{ Error string }
	if json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&e) != nil || res.StatusCode >= 500 {
		return nil, fmt.Errorf("GET %s: %s %s", path, res.Status, e.Error)
	}
	return nil, &Refused{res.StatusCode, e.Error}
}
