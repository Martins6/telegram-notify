// Package telegram is a minimal Telegram Bot API client for one-shot
// sendMessage calls.
//
// CONTRACT (implemented by the telegram task): keep these exported signatures
// stable — internal/notify depends on them.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultBaseURL is the Telegram Bot API base URL.
const DefaultBaseURL = "https://api.telegram.org"

// maxResponseBytes caps how much of a Telegram response body is read.
const maxResponseBytes = 1 << 20

// defaultTimeout is used when Client.HTTP is nil or New is called.
const defaultTimeout = 10 * time.Second

// APIError is returned when the Telegram API answers with ok=false or a
// non-2xx status.
type APIError struct {
	// Code is the HTTP status code.
	Code int
	// Description is the API "description" field.
	Description string
	// RetryAfter is the "parameters.retry_after" value (seconds) when the
	// API rate-limits the request; 0 otherwise.
	RetryAfter int
}

func (e *APIError) Error() string {
	msg := fmt.Sprintf("telegram api error %d: %s", e.Code, e.Description)
	if e.RetryAfter > 0 {
		msg += fmt.Sprintf(" (retry after %ds)", e.RetryAfter)
	}
	return msg
}

// Client calls the Telegram Bot API.
type Client struct {
	// BaseURL defaults to DefaultBaseURL.
	BaseURL string
	// HTTP defaults to a client with a 10s timeout.
	HTTP *http.Client
}

// New returns a Client with the default base URL and a 10s timeout.
func New() *Client {
	return &Client{BaseURL: DefaultBaseURL, HTTP: &http.Client{Timeout: defaultTimeout}}
}

// sendMessageRequest is the JSON body sent to the sendMessage endpoint.
// chat_id is sent as a string; Telegram accepts both int and string.
type sendMessageRequest struct {
	ChatID string `json:"chat_id"`
	Text   string `json:"text"`
}

// apiResponse is the Telegram Bot API envelope.
type apiResponse struct {
	OK          bool   `json:"ok"`
	Description string `json:"description"`
	Result      struct {
		MessageID int64 `json:"message_id"`
	} `json:"result"`
	Parameters struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

// Send calls sendMessage for chatID with text and returns the Telegram
// message_id. API failures return *APIError; transport failures return the
// underlying error wrapped with context.
func (c *Client) Send(ctx context.Context, token, chatID, text string) (int64, error) {
	if token == "" {
		return 0, errors.New("telegram: token is empty")
	}
	if chatID == "" {
		return 0, errors.New("telegram: chat id is empty")
	}

	base := c.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	base = strings.TrimRight(base, "/")

	endpoint := fmt.Sprintf("%s/bot%s/sendMessage", base, token)

	payload, err := json.Marshal(sendMessageRequest{ChatID: chatID, Text: text})
	if err != nil {
		return 0, fmt.Errorf("sendMessage: encode request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return 0, fmt.Errorf("sendMessage: build request: %w", scrubToken(err, token))
	}
	req.Header.Set("Content-Type", "application/json")

	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultTimeout}
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("sendMessage request failed: %w", scrubToken(err, token))
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if readErr != nil {
		return 0, fmt.Errorf("sendMessage: read response: %w", scrubToken(readErr, token))
	}

	var parsed apiResponse
	parseErr := json.Unmarshal(body, &parsed)

	if resp.StatusCode >= 200 && resp.StatusCode < 300 && parseErr == nil && parsed.OK {
		return parsed.Result.MessageID, nil
	}

	desc := strings.TrimSpace(parsed.Description)
	if desc == "" {
		// Fall back to a short snippet of the raw body when it is not JSON,
		// otherwise to the standard HTTP status text.
		if parseErr != nil {
			snippet := strings.TrimSpace(string(body))
			if len(snippet) > 200 {
				snippet = snippet[:200]
			}
			// Never echo the token back, even in a raw body snippet.
			desc = strings.ReplaceAll(snippet, token, "[REDACTED]")
		}
	}
	if desc == "" {
		desc = http.StatusText(resp.StatusCode)
	}
	if desc == "" {
		desc = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}

	return 0, &APIError{
		Code:        resp.StatusCode,
		Description: desc,
		RetryAfter:  parsed.Parameters.RetryAfter,
	}
}

// scrubToken returns an error that preserves the original error chain for
// errors.Is/As (e.g. context.DeadlineExceeded) but whose message never
// contains the bot token. *url.Error and other transport errors include the
// request URL, which embeds the token.
func scrubToken(err error, token string) error {
	if err == nil {
		return nil
	}
	if token == "" || !strings.Contains(err.Error(), token) {
		return err
	}
	return &redactedError{
		msg: strings.ReplaceAll(err.Error(), token, "[REDACTED]"),
		err: err,
	}
}

// redactedError carries a scrubbed message while wrapping the original error.
type redactedError struct {
	msg string
	err error
}

func (e *redactedError) Error() string { return e.msg }
func (e *redactedError) Unwrap() error { return e.err }
