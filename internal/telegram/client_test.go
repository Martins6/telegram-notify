package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	testToken  = "123456:TEST_TOKEN_SECRET"
	testChatID = "8347582793"
)

func TestSendSuccess(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody sendMessageRequest
	var gotContentType string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotContentType = r.Header.Get("Content-Type")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":42}}`))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	msgID, err := c.Send(context.Background(), testToken, testChatID, "hello world")
	if err != nil {
		t.Fatalf("Send returned error: %v", err)
	}
	if msgID != 42 {
		t.Fatalf("message id = %d, want 42", msgID)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("method = %q, want POST", gotMethod)
	}
	if want := "/bot" + testToken + "/sendMessage"; gotPath != want {
		t.Errorf("path = %q, want %q", gotPath, want)
	}
	if !strings.HasPrefix(gotContentType, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", gotContentType)
	}
	if gotBody.ChatID != testChatID {
		t.Errorf("chat_id = %q, want %q", gotBody.ChatID, testChatID)
	}
	if gotBody.Text != "hello world" {
		t.Errorf("text = %q, want %q", gotBody.Text, "hello world")
	}
}

func TestSendAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	_, err := c.Send(context.Background(), testToken, testChatID, "hi")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error type = %T, want *APIError: %v", err, err)
	}
	if apiErr.Code != 400 {
		t.Errorf("Code = %d, want 400", apiErr.Code)
	}
	if !strings.Contains(apiErr.Description, "chat not found") {
		t.Errorf("Description = %q, want it to contain %q", apiErr.Description, "chat not found")
	}
	if apiErr.RetryAfter != 0 {
		t.Errorf("RetryAfter = %d, want 0", apiErr.RetryAfter)
	}
	if !strings.Contains(err.Error(), "telegram api error 400: Bad Request: chat not found") {
		t.Errorf("Error() = %q, unexpected format", err.Error())
	}
}

func TestSendRateLimited(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":429,"parameters":{"retry_after":17},"description":"Too Many Requests: retry after 17"}`))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	_, err := c.Send(context.Background(), testToken, testChatID, "hi")
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error type = %T, want *APIError: %v", err, err)
	}
	if apiErr.Code != 429 {
		t.Errorf("Code = %d, want 429", apiErr.Code)
	}
	if apiErr.RetryAfter != 17 {
		t.Errorf("RetryAfter = %d, want 17", apiErr.RetryAfter)
	}
	if !strings.Contains(err.Error(), "retry after 17s") {
		t.Errorf("Error() = %q, want it to contain %q", err.Error(), "retry after 17s")
	}
}

func TestSendTransportErrorScrubsToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	baseURL := srv.URL
	httpClient := srv.Client()
	srv.Close()

	c := &Client{BaseURL: baseURL, HTTP: httpClient}
	_, err := c.Send(context.Background(), testToken, testChatID, "hi")
	if err == nil {
		t.Fatal("expected transport error, got nil")
	}
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("error leaks token: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "sendMessage request failed") {
		t.Errorf("error = %q, want it wrapped with context", err.Error())
	}
}

func TestSendContextDeadlineIdentifiable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := c.Send(ctx, testToken, testChatID, "hi")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want it to wrap context.Canceled", err)
	}
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("error leaks token: %q", err.Error())
	}
}

func TestSendEmptyInputsMakeNoRequest(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}

	if _, err := c.Send(context.Background(), "", testChatID, "hi"); err == nil {
		t.Error("empty token: expected error, got nil")
	}
	if _, err := c.Send(context.Background(), testToken, "", "hi"); err == nil {
		t.Error("empty chat id: expected error, got nil")
	}
	if got := hits.Load(); got != 0 {
		t.Errorf("server was hit %d times, want 0", got)
	}
}

func TestSendOKFalseWithHTTP200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: message text is empty"}`))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	_, err := c.Send(context.Background(), testToken, testChatID, "")
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error type = %T, want *APIError: %v", err, err)
	}
	if apiErr.Code != 200 {
		t.Errorf("Code = %d, want 200", apiErr.Code)
	}
	if !strings.Contains(apiErr.Description, "message text is empty") {
		t.Errorf("Description = %q, unexpected", apiErr.Description)
	}
}

func TestErrorDescriptionFallbacks(t *testing.T) {
	t.Run("non-JSON body snippet", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("bad gateway from proxy"))
		}))
		defer srv.Close()

		c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
		_, err := c.Send(context.Background(), testToken, testChatID, "hi")
		var apiErr *APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("error type = %T, want *APIError: %v", err, err)
		}
		if apiErr.Description != "bad gateway from proxy" {
			t.Errorf("Description = %q, want body snippet", apiErr.Description)
		}
	})

	t.Run("empty body uses status text", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
		_, err := c.Send(context.Background(), testToken, testChatID, "hi")
		var apiErr *APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("error type = %T, want *APIError: %v", err, err)
		}
		if apiErr.Description != http.StatusText(http.StatusInternalServerError) {
			t.Errorf("Description = %q, want status text", apiErr.Description)
		}
	})
}

func TestBaseURLTrailingSlashAndDefault(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":7}}`))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL + "/", HTTP: srv.Client()}
	msgID, err := c.Send(context.Background(), testToken, testChatID, "hi")
	if err != nil {
		t.Fatalf("Send returned error: %v", err)
	}
	if msgID != 7 {
		t.Errorf("message id = %d, want 7", msgID)
	}
	if want := "/bot" + testToken + "/sendMessage"; gotPath != want {
		t.Errorf("path = %q, want %q", gotPath, want)
	}
}
