package mining

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var receiptSessionPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
var ErrCommandReceiptUnknown = errors.New("mining command outcome unknown")

type DurableStopReceipt struct {
	Session       string `json:"session"`
	Revision      int64  `json:"revision"`
	CommandSHA256 string `json:"command_sha256"`
	State         string `json:"state"`
}

// DurableStopDigest binds the full command, including the original session.
func DurableStopDigest(command FencedCommand) (string, error) {
	return durableCommandDigest(command, "stop")
}

func durableCommandDigest(command FencedCommand, action string) (string, error) {
	command.Miner.ScriptPath = strings.TrimSpace(command.Miner.ScriptPath)
	command.Miner.ProcessName = strings.TrimSpace(command.Miner.ProcessName)
	if !receiptSessionPattern.MatchString(command.Session) || command.Revision <= 0 || command.Action != action || command.Update != nil || command.Miner.ScriptPath == "" || len(command.Miner.ScriptPath) > 1024 || command.Miner.ProcessName == "" || len(command.Miner.ProcessName) > 128 {
		return "", errors.New("invalid durable command identity")
	}
	data, err := json.Marshal(command)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// DurableCommandSession must be persisted together with the revision before
// SendDurableStop; unlike Fenced, SendDurableStop never substitutes a session.
func (c *Client) DurableCommandSession(ctx context.Context) (CommandSession, error) {
	if !c.Configured() {
		return CommandSession{}, ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.resolve("/v2/session").String(), nil)
	if err != nil {
		return CommandSession{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	client := *c.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return CommandSession{}, err
	}
	defer resp.Body.Close()
	var session CommandSession
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&session) != nil || session.Protocol != 2 || !session.Required || !receiptSessionPattern.MatchString(session.Session) {
		return CommandSession{}, ErrCommandReceiptUnknown
	}
	return session, nil
}

func (c *Client) SendDurableStop(ctx context.Context, command FencedCommand) (DurableStopReceipt, error) {
	if !c.Configured() {
		return DurableStopReceipt{}, ErrUnavailable
	}
	digest, err := DurableStopDigest(command)
	if err != nil {
		return DurableStopReceipt{}, err
	}
	body, err := json.Marshal(command)
	if err != nil {
		return DurableStopReceipt{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.resolve("/v3/stop").String(), bytes.NewReader(body))
	if err != nil {
		return DurableStopReceipt{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	client := *c.commandHTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return readDurableCommandReceipt(&client, req, command.Session, command.Revision, digest, "stopped")
}

func (c *Client) LookupDurableStop(ctx context.Context, command FencedCommand) (DurableStopReceipt, error) {
	if !c.Configured() {
		return DurableStopReceipt{}, ErrUnavailable
	}
	digest, err := DurableStopDigest(command)
	if err != nil {
		return DurableStopReceipt{}, err
	}
	target := c.resolve("/v3/receipt")
	target.RawQuery = url.Values{"session": {command.Session}, "revision": {strconv.FormatInt(command.Revision, 10)}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return DurableStopReceipt{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	client := *c.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return readDurableCommandReceipt(&client, req, command.Session, command.Revision, digest, "stopped")
}

func readDurableCommandReceipt(client *http.Client, req *http.Request, session string, revision int64, digest, success string) (DurableStopReceipt, error) {
	resp, err := client.Do(req)
	if err != nil {
		return DurableStopReceipt{}, ErrCommandReceiptUnknown
	}
	defer resp.Body.Close()
	var receipt DurableStopReceipt
	dec := json.NewDecoder(io.LimitReader(resp.Body, 4096))
	dec.DisallowUnknownFields()
	var extra any
	validState := func(state string) bool { return state == success || state == "unknown" || (success == "observation" && (state == "observed_running" || state == "observed_stopped")) }
	if resp.StatusCode != http.StatusOK || dec.Decode(&receipt) != nil || dec.Decode(&extra) != io.EOF || receipt.Session != session || receipt.Revision != revision || receipt.CommandSHA256 != digest || !validState(receipt.State) {
		return DurableStopReceipt{}, ErrCommandReceiptUnknown
	}
	if receipt.State == "unknown" {
		return receipt, ErrCommandReceiptUnknown
	}
	return receipt, nil
}
