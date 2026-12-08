package veeamspc

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// About is the part of GET /about that is stable across API versions. For the
// full document use the typed client of the version you target.
type About struct {
	ServerVersion  string `json:"serverVersion"`
	InstallationID string `json:"installationId"`
}

// ManagementAgent is the part of a management agent that is stable across API
// versions. For all fields use the typed client.
type ManagementAgent struct {
	InstanceUID     string    `json:"instanceUid"`
	LocationUID     string    `json:"locationUid"`
	OrganizationUID string    `json:"organizationUid"`
	HostName        *string   `json:"hostName"`
	FriendlyName    *string   `json:"friendlyName"`
	Version         string    `json:"version"`
	Status          string    `json:"status"`
	Type            string    `json:"type"`
	LastHeartbeat   time.Time `json:"lastHeartbeatTime"`
}

// get performs an authenticated GET below /api/v3 and returns the 2xx body.
func (c *Client) get(ctx context.Context, version, path string, q url.Values) ([]byte, error) {
	u := *c.base
	u.Path += APIPath + path
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Client-Version", version)
	if err := c.authorize(ctx, req); err != nil {
		return nil, err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, wrapTransport(err)
	}
	if err := CheckResponse(resp); err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

func (c *Client) about(ctx context.Context, version string) (*About, error) {
	b, err := c.get(ctx, version, "/about", nil)
	if err != nil {
		return nil, err
	}
	var env struct {
		Data About `json:"data"`
	}
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, err
	}
	return &env.Data, nil
}

// About returns the server's About information. It doubles as a connection
// and credential test: a wrong key yields an *Error with IsUnauthorized true.
func (c *Client) About(ctx context.Context) (*About, error) { return c.about(ctx, c.Version()) }

// ManagementAgents lists management agents. limit and offset page the result;
// a zero limit uses the server default.
func (c *Client) ManagementAgents(ctx context.Context, limit, offset int) ([]ManagementAgent, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	b, err := c.get(ctx, c.Version(), "/infrastructure/managementAgents", q)
	if err != nil {
		return nil, err
	}
	var env struct {
		Data []ManagementAgent `json:"data"`
	}
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, err
	}
	return env.Data, nil
}
