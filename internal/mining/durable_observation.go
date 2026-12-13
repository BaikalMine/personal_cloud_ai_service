package mining

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

type DurableObservationReceipt = DurableStopReceipt

func DurableObservationDigest(command FencedCommand) (string,error) { return durableCommandDigest(command,"barrier") }

func (c *Client) SendDurableObservation(ctx context.Context, command FencedCommand) (DurableObservationReceipt,error) {
	if !c.Configured() { return DurableObservationReceipt{},ErrUnavailable }
	digest,err := DurableObservationDigest(command); if err != nil { return DurableObservationReceipt{},err }
	body,err := json.Marshal(command); if err != nil { return DurableObservationReceipt{},err }
	req,err := http.NewRequestWithContext(ctx,http.MethodPost,c.resolve("/v3/observe").String(),bytes.NewReader(body)); if err != nil { return DurableObservationReceipt{},err }
	req.Header.Set("Authorization","Bearer "+c.token); req.Header.Set("Content-Type","application/json")
	client := *c.commandHTTP; client.CheckRedirect = func(*http.Request,[]*http.Request) error { return http.ErrUseLastResponse }
	return readDurableCommandReceipt(&client,req,command.Session,command.Revision,digest,"observation")
}

func (c *Client) LookupDurableObservation(ctx context.Context, command FencedCommand) (DurableObservationReceipt,error) {
	if !c.Configured() { return DurableObservationReceipt{},ErrUnavailable }
	digest,err := DurableObservationDigest(command); if err != nil { return DurableObservationReceipt{},err }
	target := c.resolve("/v3/receipt"); target.RawQuery = url.Values{"session":{command.Session},"revision":{strconv.FormatInt(command.Revision,10)}}.Encode()
	req,err := http.NewRequestWithContext(ctx,http.MethodGet,target.String(),nil); if err != nil { return DurableObservationReceipt{},err }
	req.Header.Set("Authorization","Bearer "+c.token)
	client := *c.http; client.CheckRedirect = func(*http.Request,[]*http.Request) error { return http.ErrUseLastResponse }
	return readDurableCommandReceipt(&client,req,command.Session,command.Revision,digest,"observation")
}
