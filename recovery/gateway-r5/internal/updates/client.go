package updates

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxResponseBytes = 1 << 20

const (
	requestTimeout        = 8 * time.Second
	cleanupRequestTimeout = 3 * time.Minute
	installTimeout        = 25 * time.Minute
)

var ErrUnavailable = errors.New("update agent is unavailable")

type Client struct {
	baseURL *url.URL
	token   string
	http    *http.Client
	cleanup *http.Client
	install *http.Client
}

func NewClient(baseURL *url.URL, token string) *Client {
	return &Client{
		baseURL: baseURL,
		token:   strings.TrimSpace(token),
		http:    &http.Client{Timeout: requestTimeout},
		cleanup: &http.Client{Timeout: cleanupRequestTimeout},
		install: &http.Client{Timeout: installTimeout},
	}
}

func (c *Client) Configured() bool {
	return c != nil && c.baseURL != nil && len(c.token) >= 32
}

func (c *Client) Status(ctx context.Context) (Status, error) {
	return c.do(c.http, ctx, http.MethodGet, "/v1/status", nil)
}

func (c *Client) Check(ctx context.Context, request Request) (Status, error) {
	return c.command(c.http, ctx, "/v1/check", request)
}

func (c *Client) Install(ctx context.Context, request Request) (Status, error) {
	return c.command(c.install, ctx, "/v1/install", request)
}

func (c *Client) DeleteComfyOutputs(ctx context.Context, files []ComfyOutputFile) (ComfyOutputDeleteResult, error) {
	return c.deleteComfyAssets(ctx, "/v1/comfy-output/delete", files)
}

func (c *Client) DeleteComfyAssets(ctx context.Context, files []ComfyAssetFile) (ComfyAssetDeleteResult, error) {
	return c.deleteComfyAssets(ctx, "/v1/comfy-asset/delete", files)
}

func (c *Client) deleteComfyAssets(ctx context.Context, endpoint string, files []ComfyAssetFile) (ComfyAssetDeleteResult, error) {
	if !c.Configured() {
		return ComfyAssetDeleteResult{}, ErrUnavailable
	}
	payload, err := json.Marshal(ComfyAssetDeleteRequest{Files: files})
	if err != nil {
		return ComfyAssetDeleteResult{}, err
	}
	target := *c.baseURL
	target.Path = endpoint
	target.RawQuery = ""
	target.Fragment = ""
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(payload))
	if err != nil {
		return ComfyAssetDeleteResult{}, err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	response, err := c.cleanup.Do(request)
	if err != nil {
		return ComfyAssetDeleteResult{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer response.Body.Close()
	var result ComfyAssetDeleteResult
	if err := json.NewDecoder(io.LimitReader(response.Body, maxResponseBytes)).Decode(&result); err != nil {
		return ComfyOutputDeleteResult{}, fmt.Errorf("decode ComfyUI output delete response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return result, fmt.Errorf("update agent returned %s", response.Status)
	}
	return result, nil
}

func (c *Client) command(client *http.Client, ctx context.Context, path string, command Request) (Status, error) {
	payload, err := json.Marshal(command)
	if err != nil {
		return Status{}, err
	}
	return c.do(client, ctx, http.MethodPost, path, bytes.NewReader(payload))
}

func (c *Client) do(client *http.Client, ctx context.Context, method, path string, body io.Reader) (Status, error) {
	if !c.Configured() {
		return Status{Message: "Агент обновлений не настроен."}, ErrUnavailable
	}
	target := *c.baseURL
	target.Path = path
	target.RawQuery = ""
	target.Fragment = ""
	request, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return Status{}, err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		return Status{Message: "Агент обновлений недоступен."}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer response.Body.Close()
	var status Status
	if err := json.NewDecoder(io.LimitReader(response.Body, maxResponseBytes)).Decode(&status); err != nil {
		return Status{}, fmt.Errorf("decode update agent response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if status.Message == "" {
			status.Message = "Агент обновлений отклонил команду."
		}
		return status, fmt.Errorf("update agent returned %s", response.Status)
	}
	status.Available = true
	return status, nil
}
