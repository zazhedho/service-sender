package brevo

import (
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

const apiBaseURL = "https://api.brevo.com/v3"

type Event struct {
	Email  string `json:"email"`
	Event  string `json:"event"`
	Date   string `json:"date"`
	Reason string `json:"reason,omitempty"`
}

type Client struct {
	apiKey  string
	http    *http.Client
	baseURL string
}

func NewClient(apiKey string) *Client {
	return &Client{apiKey: strings.TrimSpace(apiKey), http: &http.Client{Timeout: 30 * time.Second}, baseURL: apiBaseURL}
}

func (c *Client) GetEvents(ctx context.Context, messageID string) ([]Event, error) {
	if c == nil || c.apiKey == "" {
		return nil, errors.New("brevo API is not configured")
	}
	query := url.Values{}
	query.Set("messageId", messageID)
	query.Set("days", "90")
	query.Set("limit", "5000")
	query.Set("sort", "asc")
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.baseURL, "/")+"/smtp/statistics/events?"+query.Encode(), nil)
	if err != nil {
		return nil, errors.New("could not create Brevo status request")
	}
	request.Header.Set("api-key", c.apiKey)
	request.Header.Set("Accept", "application/json")
	response, err := c.http.Do(request)
	if err != nil {
		return nil, errors.New("brevo status request failed")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("brevo status request failed with HTTP %d", response.StatusCode)
	}
	var result struct {
		Events []Event `json:"events"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result); err != nil {
		return nil, errors.New("could not decode Brevo status response")
	}
	return result.Events, nil
}
