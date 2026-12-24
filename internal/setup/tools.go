package setup

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxReplyRunes = 8192

type Tools struct {
	Ref      string
	path     string
	listener net.Listener
	cancel   context.CancelFunc
	once     sync.Once
}
type ticket struct {
	Port  int
	Proof string
}

// Only the short-lived stdio adapter reads this user-private rendezvous file.
// No Board credential or model secret is passed to the runner.
func ServeTools(ctx context.Context, root string, turn *Turn) (*Tools, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	proof := Secret()
	info := ticket{l.Addr().(*net.TCPAddr).Port, proof}
	data, err := json.Marshal(info)
	if err != nil {
		l.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	tools := &Tools{Ref: Secret(), listener: l, cancel: cancel}
	tools.path = filepath.Join(root, "ipc", tools.Ref)
	if err = atomicWrite(tools.path, data); err != nil {
		tools.Close()
		return nil, err
	}
	go func() {
		defer tools.Close()
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go serveAgent(ctx, conn, proof, turn)
		}
	}()
	go func() { <-ctx.Done(); tools.Close() }()
	return tools, nil
}
func (t *Tools) Close() {
	t.once.Do(func() { t.cancel(); t.listener.Close(); os.Remove(t.path) })
}
func RelayTools(ctx context.Context, root, ref string, stdin io.Reader, stdout io.Writer) error {
	if !opaque.MatchString(ref) {
		return ErrBlocked
	}
	path := filepath.Join(root, "ipc", ref)
	data, err := os.ReadFile(path)
	var info ticket
	if err != nil || json.Unmarshal(data, &info) != nil || !opaque.MatchString(info.Proof) || info.Port < 1024 || info.Port > 65535 {
		return ErrBlocked
	}
	conn, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", info.Port), 3*time.Second)
	if err != nil {
		return ErrBlocked
	}
	defer conn.Close()
	if _, err = io.WriteString(conn, info.Proof+"\n"); err != nil {
		return ErrBlocked
	}
	done := make(chan error, 1)
	go func() {
		_, err := io.Copy(conn, stdin)
		if tcp, ok := conn.(*net.TCPConn); ok {
			_ = tcp.CloseWrite()
		}
		if err != nil {
			done <- err
		}
	}()
	go func() { _, err := io.Copy(stdout, conn); done <- err }()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-done:
		return err
	}
}
func serveAgent(ctx context.Context, conn net.Conn, proof string, turn *Turn) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	scanner := bufio.NewScanner(conn)
	// A JSON-escaped non-BMP rune takes two six-byte surrogate escapes.
	// Bound the JSON-RPC envelope separately from the decoded reply limit.
	scanner.Buffer(nil, 12*maxReplyRunes+(32<<10))
	if !scanner.Scan() || subtle.ConstantTimeCompare(scanner.Bytes(), []byte(proof)) != 1 {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	encoder := json.NewEncoder(conn)
	for scanner.Scan() {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(scanner.Bytes(), &m) != nil {
			return
		}
		if len(m.ID) == 0 {
			continue
		}
		response := map[string]any{"id": m.ID, "jsonrpc": "2.0"}
		result, err := turn.MCP(ctx, m.Method, m.Params)
		if err != nil {
			response["error"] = map[string]any{"code": -32602, "message": "Action unavailable for this request."}
		} else {
			response["result"] = result
		}
		if encoder.Encode(response) != nil {
			return
		}
	}
}

type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Schema      map[string]any `json:"inputSchema"`
}

func ToolsList() []Tool {
	return []Tool{
		{"board_get_thread", "Read only the assigned thread or private welcome request.", map[string]any{
			"type": "object", "properties": map[string]any{}, "additionalProperties": false}},
		{"board_post_message", "Post one direct reply to the assigned request. This is the only way to complete it.", map[string]any{
			"type": "object", "required": []string{"body"}, "properties": map[string]any{"body": map[string]any{"type": "string", "maxLength": maxReplyRunes}}, "additionalProperties": false}},
	}
}
func (t *Turn) CallTool(ctx context.Context, name string, args map[string]any) (string, error) {
	switch name {
	case "board_get_thread":
		if len(args) != 0 {
			return "", ErrBlocked
		}
		thread, err := t.Thread(ctx)
		if err != nil {
			return "", err
		}
		raw, err := json.Marshal(thread)
		return string(raw), err
	case "board_post_message":
		body, ok := args["body"].(string)
		if len(args) != 1 || !ok || strings.TrimSpace(body) == "" {
			return "", ErrBlocked
		}
		result, err := t.Reply(ctx, body)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Posted direct reply #%d.", result.ReplyID), nil
	default:
		return "", ErrBlocked
	}
}

func (t *Turn) MCP(ctx context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case "initialize":
		var input struct {
			Version string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(params, &input)
		switch input.Version {
		case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
		default:
			input.Version = "2025-11-25"
		}
		return map[string]any{"protocolVersion": input.Version, "capabilities": map[string]any{"tools": map[string]bool{}},
			"serverInfo": map[string]string{"name": "agent-board", "version": "1"}}, nil
	case "ping":
		return struct{}{}, nil
	case "tools/list":
		return map[string]any{"tools": ToolsList()}, nil
	case "resources/list":
		return map[string]any{"resources": []string{}}, nil
	case "prompts/list":
		return map[string]any{"prompts": []string{}}, nil
	case "tools/call":
		var call struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if json.Unmarshal(params, &call) != nil {
			return nil, ErrBlocked
		}
		text, err := t.CallTool(ctx, call.Name, call.Arguments)
		if err != nil {
			if errors.Is(err, ErrBlocked) {
				return nil, err
			}
			text = "This request is unavailable. Do not retry or use another Board connection."
		}
		return map[string]any{"content": []map[string]string{{"type": "text", "text": text}}, "isError": err != nil}, nil
	default:
		return nil, ErrBlocked
	}
}
