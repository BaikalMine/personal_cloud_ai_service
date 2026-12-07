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
	"strconv"
	"strings"
)

type GPUStartCapability struct {
	Protocol             int    `json:"protocol"`
	Required             bool   `json:"gpu_start_permit_required"`
	Session              string `json:"owner_session"`
	DurableStartReceipts bool   `json:"durable_start_receipts"`
}

type GPUStartPermit struct {
	ID            string `json:"id"`
	InstanceID    string `json:"instance_id"`
	Token         string `json:"token"`
	CommandSHA256 string `json:"command_sha256"`
}

type DurableGPUStartCommand struct {
	Session  string         `json:"session"`
	Revision int64          `json:"revision"`
	Miner    Request        `json:"miner"`
	Permit   GPUStartPermit `json:"permit"`
}

func DurableGPUStartDigest(command DurableGPUStartCommand) (string, error) {
	command.Miner.ScriptPath = strings.TrimSpace(command.Miner.ScriptPath)
	command.Miner.ProcessName = strings.TrimSpace(command.Miner.ProcessName)
	validHex := func(value string, length int) bool {
		decoded, err := hex.DecodeString(value)
		return err == nil && len(decoded) == length && hex.EncodeToString(decoded) == value
	}
	if !validOwnerSession(command.Session) || command.Permit.InstanceID != command.Session || command.Revision <= 0 || command.Miner.ScriptPath == "" || len(command.Miner.ScriptPath) > 1024 || command.Miner.ProcessName == "" || len(command.Miner.ProcessName) > 128 || !validHex(command.Permit.ID, 16) || !validHex(command.Permit.Token, 32) || !validHex(command.Permit.CommandSHA256, 32) {
		return "", errors.New("invalid durable GPU start command")
	}
	data, err := json.Marshal(command)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func (c *Client) SendDurableGPUStart(ctx context.Context, command DurableGPUStartCommand) (DurableStartReceipt, error) {
	if !c.Configured() {
		return DurableStartReceipt{}, ErrUnavailable
	}
	digest, err := DurableGPUStartDigest(command)
	if err != nil {
		return DurableStartReceipt{}, err
	}
	body, err := json.Marshal(command)
	if err != nil {
		return DurableStartReceipt{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.resolve("/v4/start-durable").String(), bytes.NewReader(body))
	if err != nil {
		return DurableStartReceipt{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	client := *c.commandHTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return readDurableCommandReceipt(&client, req, command.Session, command.Revision, digest, "started")
}

func (c *Client) LookupDurableGPUStart(ctx context.Context, command DurableGPUStartCommand) (DurableStartReceipt, error) {
	if !c.Configured() {
		return DurableStartReceipt{}, ErrUnavailable
	}
	digest, err := DurableGPUStartDigest(command)
	if err != nil {
		return DurableStartReceipt{}, err
	}
	return c.LookupDurableGPUStartReceipt(ctx, command.Session, command.Revision, digest)
}

// LookupDurableGPUStartReceipt requires only the non-secret persisted command
// identity. It does not imply the process is currently running.
func (c *Client) LookupDurableGPUStartReceipt(ctx context.Context, session string, revision int64, digest string) (DurableStartReceipt, error) {
	if !c.Configured() {
		return DurableStartReceipt{}, ErrUnavailable
	}
	decoded, err := hex.DecodeString(digest)
	if !validOwnerSession(session) || revision <= 0 || err != nil || len(decoded) != sha256.Size || hex.EncodeToString(decoded) != digest {
		return DurableStartReceipt{}, errors.New("invalid durable GPU start receipt identity")
	}
	target := c.resolve("/v3/receipt")
	target.RawQuery = url.Values{"session": {session}, "revision": {strconv.FormatInt(revision, 10)}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return DurableStartReceipt{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	client := *c.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return readDurableCommandReceipt(&client, req, session, revision, digest, "started")
}

func (c *Client) GPUStartCapability(ctx context.Context) (GPUStartCapability, error) {
	var capability GPUStartCapability
	if !c.Configured() {
		return capability, ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.resolve("/v4/capabilities").String(), nil)
	if err != nil {
		return capability, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	client := *c.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return capability, err
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(io.LimitReader(resp.Body, 4097))
	var extra any
	if resp.StatusCode != http.StatusOK || dec.Decode(&capability) != nil || dec.Decode(&extra) != io.EOF || capability.Protocol != 4 || !capability.Required || !validOwnerSession(capability.Session) {
		return GPUStartCapability{}, errors.New("mining GPU permit capability unavailable")
	}
	return capability, nil
}

func validOwnerSession(session string) bool {
	value, err := hex.DecodeString(session)
	return err == nil && len(value) == 16 && hex.EncodeToString(value) == session
}

// SendGPUStart never retries an ambiguous request.
func (c *Client) SendGPUStart(ctx context.Context, session string, revision int64, miner Request, permit GPUStartPermit) (CommandResult, error) {
	var result CommandResult
	if !c.Configured() || !validOwnerSession(session) || permit.InstanceID != session || revision <= 0 {
		return result, errors.New("invalid mining GPU permit request")
	}
	payload, err := json.Marshal(struct {
		Session  string         `json:"session"`
		Revision int64          `json:"revision"`
		Miner    Request        `json:"miner"`
		Permit   GPUStartPermit `json:"permit"`
	}{session, revision, miner, permit})
	if err != nil {
		return result, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.resolve("/v4/start").String(), bytes.NewReader(payload))
	if err != nil {
		return result, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	client := *c.commandHTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return result, err
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes+1))
	var extra any
	if resp.StatusCode != http.StatusOK || dec.Decode(&result) != nil || dec.Decode(&extra) != io.EOF || result.Session != session || result.Revision != revision || !result.State.Available || !result.State.Running {
		return CommandResult{}, errors.New("mining GPU start unconfirmed")
	}
	return result, nil
}
