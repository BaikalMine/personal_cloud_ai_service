package mining

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

// DurableStartReceipt has the same identity and journal format as a stop.
type DurableStartReceipt = DurableStopReceipt

func DurableStartDigest(command FencedCommand) (string, error) {
	return durableCommandDigest(command, "start")
}

// The caller persists session, revision, and command before invoking this
// method. Neither a transport error nor an unknown receipt permits a retry
// with a new identity.
func (c *Client) SendDurableStart(ctx context.Context, command FencedCommand) (DurableStartReceipt, error) {
	if !c.Configured() { return DurableStartReceipt{}, ErrUnavailable }
	digest, err := DurableStartDigest(command); if err != nil { return DurableStartReceipt{}, err }
	body, err := json.Marshal(command); if err != nil { return DurableStartReceipt{}, err }
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.resolve("/v3/start").String(), bytes.NewReader(body)); if err != nil { return DurableStartReceipt{}, err }
	req.Header.Set("Authorization", "Bearer "+c.token); req.Header.Set("Content-Type", "application/json")
	client := *c.commandHTTP; client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return readDurableCommandReceipt(&client, req, command.Session, command.Revision, digest, "started")
}

func (c *Client) LookupDurableStart(ctx context.Context, command FencedCommand) (DurableStartReceipt, error) {
	if !c.Configured() { return DurableStartReceipt{}, ErrUnavailable }
	digest, err := DurableStartDigest(command); if err != nil { return DurableStartReceipt{}, err }
	target := c.resolve("/v3/receipt"); target.RawQuery = url.Values{"session": {command.Session}, "revision": {strconv.FormatInt(command.Revision, 10)}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil); if err != nil { return DurableStartReceipt{}, err }
	req.Header.Set("Authorization", "Bearer "+c.token)
	client := *c.http; client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return readDurableCommandReceipt(&client, req, command.Session, command.Revision, digest, "started")
}
