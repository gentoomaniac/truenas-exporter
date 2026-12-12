// Package truenas talks to the TrueNAS JSON-RPC 2.0 websocket API (TrueNAS SCALE 25.04 and later).
package truenas

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/coder/websocket"
)

// maxMessageBytes bounds a single API response; pool.query on large systems is far smaller.
const maxMessageBytes = 16 << 20

// RPCError is the error object of a JSON-RPC response.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("rpc error %d: %s", e.Code, e.Message)
}

type request struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  []any  `json:"params"`
}

type response struct {
	ID     *int            `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *RPCError       `json:"error"`
}

// Client is a lazily connected API client. It is not safe for concurrent use: a device
// is polled by exactly one goroutine.
type Client struct {
	url        string
	apiKey     string
	httpClient *http.Client

	conn   *websocket.Conn
	nextID int
}

// NewClient prepares a client for host (hostname or ip, optionally with port). Nothing is
// dialed until the first Call.
func NewClient(host, apiKey string, insecureSkipVerify bool) *Client {
	return &Client{
		url:    "wss://" + host + "/api/current",
		apiKey: apiKey,
		httpClient: &http.Client{Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: insecureSkipVerify}, //nolint:gosec // opt-in for self-signed certificates
		}},
	}
}

// Close drops the connection; the next Call connects and logs in again.
func (c *Client) Close() {
	if c.conn != nil {
		_ = c.conn.CloseNow()
		c.conn = nil
	}
}

// Call invokes an API method and decodes its result into result. A transport failure
// closes the connection so the next call reconnects.
func (c *Client) Call(ctx context.Context, method string, params []any, result any) error {
	if c.conn == nil {
		if err := c.connect(ctx); err != nil {
			return err
		}
	}

	err := c.roundTrip(ctx, method, params, result)

	var rpcErr *RPCError
	if err != nil && !errors.As(err, &rpcErr) {
		c.Close()
	}

	return err
}

func (c *Client) connect(ctx context.Context) error {
	conn, _, err := websocket.Dial(ctx, c.url, &websocket.DialOptions{HTTPClient: c.httpClient})
	if err != nil {
		return fmt.Errorf("connecting to %s: %w", c.url, err)
	}
	conn.SetReadLimit(maxMessageBytes)
	c.conn = conn

	var loggedIn bool
	if err := c.roundTrip(ctx, "auth.login_with_api_key", []any{c.apiKey}, &loggedIn); err != nil {
		c.Close()
		return fmt.Errorf("logging in: %w", err)
	}
	if !loggedIn {
		c.Close()
		return errors.New("logging in: api key rejected")
	}

	return nil
}

func (c *Client) roundTrip(ctx context.Context, method string, params []any, result any) error {
	c.nextID++
	id := c.nextID

	payload, err := json.Marshal(request{JSONRPC: "2.0", ID: id, Method: method, Params: params})
	if err != nil {
		return err
	}
	if err := c.conn.Write(ctx, websocket.MessageText, payload); err != nil {
		return fmt.Errorf("sending %s: %w", method, err)
	}

	// The server may interleave notifications (no id); skip until our answer arrives.
	for {
		_, data, err := c.conn.Read(ctx)
		if err != nil {
			return fmt.Errorf("waiting for %s: %w", method, err)
		}

		var resp response
		if err := json.Unmarshal(data, &resp); err != nil {
			return fmt.Errorf("decoding %s response: %w", method, err)
		}
		if resp.ID == nil || *resp.ID != id {
			continue
		}
		if resp.Error != nil {
			return fmt.Errorf("%s: %w", method, resp.Error)
		}
		if err := json.Unmarshal(resp.Result, result); err != nil {
			return fmt.Errorf("decoding %s result: %w", method, err)
		}

		return nil
	}
}
