package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os/exec"
	"strings"
)

type BridgeConfig struct {
	Endpoint, Host, User string
	TokenFunc            func(context.Context) (string, error)
	RefreshFunc          func(context.Context) error
	Client               *http.Client
}

func (c BridgeConfig) command(ctx context.Context, action string) *exec.Cmd {
	args := []string{"auth", action, "--host", c.Host}
	if c.User != "" {
		args = append(args, "--user", c.User)
	}
	return exec.CommandContext(ctx, "gt", args...)
}

func RunBridge(ctx context.Context, c BridgeConfig, in io.Reader, out io.Writer) error {
	if c.Client == nil {
		c.Client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	if c.TokenFunc == nil {
		c.TokenFunc = func(ctx context.Context) (string, error) {
			b, err := c.command(ctx, "token").Output()
			return strings.TrimSpace(string(b)), err
		}
	}
	if c.RefreshFunc == nil {
		c.RefreshFunc = func(ctx context.Context) error { return c.command(ctx, "refresh").Run() }
	}
	s := bufio.NewScanner(in)
	s.Buffer(nil, 4<<20)
	enc := json.NewEncoder(out)
	for s.Scan() {
		line := bytes.TrimSpace(s.Bytes())
		if len(line) == 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		frame, err := c.post(ctx, line)
		if err != nil {
			var req struct {
				ID json.RawMessage `json:"id"`
			}
			if json.Unmarshal(line, &req) != nil || req.ID == nil {
				continue
			}
			if err := enc.Encode(Object{"jsonrpc": "2.0", "id": req.ID, "error": Object{"code": -32000, "message": "MCP request failed"}}); err != nil {
				return err
			}
		} else if len(frame) > 0 {
			if err := enc.Encode(frame); err != nil {
				return err
			}
		}
	}
	return s.Err()
}

func (c BridgeConfig) post(ctx context.Context, line []byte) (json.RawMessage, error) {
	for attempt := 0; ; attempt++ {
		token, err := c.TokenFunc(ctx)
		if err != nil || strings.TrimSpace(token) == "" {
			return nil, errors.New("missing token")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(line))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.Client.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == 401 && attempt == 0 && c.RefreshFunc != nil {
			resp.Body.Close()
			if err := c.RefreshFunc(ctx); err != nil {
				return nil, err
			}
			continue
		}
		defer resp.Body.Close()
		switch resp.StatusCode {
		case 202, 204:
			return nil, nil
		case 200:
			b, err := io.ReadAll(resp.Body)
			if err != nil {
				return nil, err
			}
			b = bytes.TrimSpace(b)
			if len(b) == 0 {
				return nil, nil
			}
			var reply struct {
				Version string `json:"jsonrpc"`
			}
			if json.Unmarshal(b, &reply) == nil && reply.Version == "2.0" {
				return b, nil
			}
		}
		return nil, errors.New("invalid MCP response")
	}
}
