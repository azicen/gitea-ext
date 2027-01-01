package runner

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type acpObject map[string]any
type acpClient struct {
	proc     *exec.Cmd
	stdin    io.WriteCloser
	enc      *json.Encoder
	scan     *bufio.Scanner
	readOnly bool
	output   strings.Builder
	stderr   bytes.Buffer
}

type acpModel struct{ ModelID, ID, Name string }
type acpSession struct {
	SessionID       string
	Models          struct{ AvailableModels []acpModel }
	AvailableModels []acpModel
}
type acpError struct {
	Code    int
	Message string
}

func (e *acpError) Error() string { return strconv.Itoa(e.Code) + " " + e.Message }

func startACP(ctx context.Context, cmd, extraArgs, tokenEnvs []string, dir string, readOnly bool) (*acpClient, error) {
	if len(cmd) == 0 {
		return nil, errors.New("missing ACP command")
	}
	p := exec.CommandContext(ctx, cmd[0], append(cmd[1:len(cmd):len(cmd)], extraArgs...)...)
	p.Dir = dir
	p.Env = filteredEnv(os.Environ(), tokenEnvs)
	p.WaitDelay = 2 * time.Second
	in, err := p.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := p.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	c := &acpClient{proc: p, stdin: in, enc: json.NewEncoder(in), scan: bufio.NewScanner(out), readOnly: readOnly}
	c.scan.Buffer(nil, 4<<20)
	p.Stderr = &c.stderr
	if err = p.Start(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *acpClient) close() error {
	c.stdin.Close()
	timer := time.AfterFunc(2*time.Second, func() { c.proc.Process.Kill() })
	defer timer.Stop()
	return c.proc.Wait()
}

func (c *acpClient) session(dir string) (acpSession, error) {
	var s acpSession
	err := c.call(1, "initialize", acpObject{"protocolVersion": 1, "clientCapabilities": acpObject{}, "clientInfo": acpObject{"name": "gitea-ext-runner", "version": "0.1.0"}}, nil)
	if err == nil {
		err = c.call(2, "session/new", acpObject{"cwd": dir, "mcpServers": []string{}}, &s)
	}
	return s, err
}

type acpParams struct {
	Update  struct{ Content json.RawMessage }
	Options []struct{ Kind, OptionID string }
}

func (c *acpClient) call(id int, method string, params acpObject, result any) error {
	if err := c.enc.Encode(acpObject{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return err
	}
	for c.scan.Scan() {
		var m struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
			Result json.RawMessage
			Error  *acpError
		}
		if err := json.Unmarshal(c.scan.Bytes(), &m); err != nil {
			return err
		}
		if m.Method != "" {
			if len(m.ID) > 0 {
				reply := acpObject{"jsonrpc": "2.0", "id": m.ID}
				if m.Method == "session/request_permission" {
					var p acpParams
					if err := json.Unmarshal(m.Params, &p); err != nil {
						return err
					}
					reply["result"] = acpObject{"outcome": c.permission(p)}
				} else {
					reply["error"] = acpObject{"code": -32601, "message": "Method not found"}
				}
				if err := c.enc.Encode(reply); err != nil {
					return err
				}
			} else if m.Method == "session/update" {
				var p acpParams
				if json.Unmarshal(m.Params, &p) == nil {
					c.update(p.Update.Content)
				}
			}
			continue
		}
		if string(m.ID) != strconv.Itoa(id) {
			continue
		}
		if m.Error != nil {
			return m.Error
		}
		if len(m.Result) == 0 {
			return errors.New("missing ACP result")
		}
		if result != nil {
			return json.Unmarshal(m.Result, result)
		}
		return nil
	}
	if err := c.scan.Err(); err != nil {
		return err
	}
	return io.ErrUnexpectedEOF
}

func (c *acpClient) update(raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	type block struct{ Type, Text string }
	var blocks []block
	if raw[0] == '[' {
		if json.Unmarshal(raw, &blocks) != nil {
			return
		}
	} else {
		blocks = make([]block, 1)
		if json.Unmarshal(raw, &blocks[0]) != nil {
			return
		}
	}
	for _, b := range blocks {
		if b.Type == "" || b.Type == "text" {
			c.output.WriteString(b.Text)
		}
	}
}

func (c *acpClient) permission(p acpParams) acpObject {
	kind := "allow"
	var id string
	if c.readOnly {
		kind = "reject"
	} else if len(p.Options) > 0 {
		id = p.Options[0].OptionID
	}
	for _, o := range p.Options {
		if o.Kind == kind+"_once" || o.Kind == kind+"_always" {
			id = o.OptionID
			break
		}
	}
	if id == "" {
		return acpObject{"outcome": "cancelled"}
	}
	return acpObject{"outcome": "selected", "optionId": id}
}

func RunACP(ctx context.Context, cmd, extraArgs, tokenEnvs []string, req TaskRequest) (TaskResult, error) {
	c, err := startACP(ctx, cmd, extraArgs, tokenEnvs, req.WorkDir, IsReadOnlyRole(req.Role))
	if err != nil {
		return TaskResult{}, err
	}
	s, err := c.session(req.WorkDir)
	if err == nil && s.SessionID == "" {
		err = errors.New("missing ACP sessionId")
	}
	var rpcErr *acpError
	if err == nil && req.Model != "" {
		err = c.call(3, "session/set_model", acpObject{"sessionId": s.SessionID, "modelId": req.Model}, nil)
		if errors.As(err, &rpcErr) {
			err = nil
		}
	}
	if err == nil {
		err = c.call(4, "session/prompt", acpObject{"sessionId": s.SessionID, "prompt": []acpObject{{"type": "text", "text": req.Prompt}}}, nil)
	}
	waitErr := c.close()
	if ctx.Err() != nil {
		return TaskResult{}, ctx.Err()
	}
	if errors.As(err, &rpcErr) {
		return classify(1, c.output.String(), rpcErr.Error()+" "+c.stderr.String()), nil
	}
	if err != nil {
		return TaskResult{}, err
	}
	var exit *exec.ExitError
	if waitErr != nil && !errors.As(waitErr, &exit) {
		return TaskResult{}, waitErr
	}
	return classify(c.proc.ProcessState.ExitCode(), c.output.String(), c.stderr.String()), nil
}

func discoverACPModels(cmd, extraArgs []string, tokenEnvs ...string) []string {
	if len(cmd) == 0 {
		return nil
	}
	if _, err := exec.LookPath(cmd[0]); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dir := os.TempDir()
	c, err := startACP(ctx, cmd, extraArgs, tokenEnvs, dir, true)
	if err != nil {
		return nil
	}
	s, err := c.session(dir)
	if c.close() != nil || err != nil || ctx.Err() != nil {
		return nil
	}
	var models []string
	for _, m := range append(s.Models.AvailableModels, s.AvailableModels...) {
		if id := cmp.Or(m.ModelID, m.ID, m.Name); id != "" {
			models = append(models, id)
		}
	}
	return models
}
