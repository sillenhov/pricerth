package trade

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL is the trade API host.
const DefaultBaseURL = "https://www.pathofexile.com"

// FetchBatch is the most ids one fetch call accepts.
const FetchBatch = 10

// Client talks to the trade2 API (search, fetch, bulk exchange).
type Client struct {
	HTTP      *http.Client
	BaseURL   string   // DefaultBaseURL if empty
	Realm     string   // "poe2" if empty
	UserAgent string   // sent on every request
	POESESSID string   // optional session cookie; empty = anonymous
	Limiter   *Limiter // nil = no client-side limiting (tests only)
}

// NewClient returns a client; httpClient nil = a client with a 15 s timeout.
func NewClient(httpClient *http.Client, userAgent, poesessid string, limiter *Limiter) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &Client{HTTP: httpClient, UserAgent: userAgent, POESESSID: poesessid, Limiter: limiter}
}

func (c *Client) base() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return DefaultBaseURL
}

func (c *Client) realm() string {
	if c.Realm != "" {
		return c.Realm
	}
	return "poe2"
}

// Search runs a search in league.
func (c *Client) Search(ctx context.Context, league string, req *SearchRequest) (*SearchResponse, error) {
	u := fmt.Sprintf("%s/api/trade2/search/%s/%s", c.base(), c.realm(), url.PathEscape(league))
	var out SearchResponse
	if err := c.do(ctx, PolicySearch, "search", http.MethodPost, u, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Fetch fetches up to FetchBatch listings of the search queryID. Listings that
// disappeared since the search (null entries) are skipped.
func (c *Client) Fetch(ctx context.Context, queryID string, ids []string) ([]FetchResult, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > FetchBatch {
		ids = ids[:FetchBatch]
	}
	u := fmt.Sprintf("%s/api/trade2/fetch/%s?query=%s", c.base(), strings.Join(ids, ","), url.QueryEscape(queryID))
	var out FetchResponse
	if err := c.do(ctx, PolicyFetch, "fetch", http.MethodGet, u, nil, &out); err != nil {
		return nil, err
	}
	res := make([]FetchResult, 0, len(out.Result))
	for _, r := range out.Result {
		if r != nil {
			res = append(res, *r)
		}
	}
	return res, nil
}

// FetchFirst fetches the first max (≤ 20 for pricing) results of a search in
// batches of FetchBatch. On an error after the first batch it returns the
// listings fetched so far together with the error.
func (c *Client) FetchFirst(ctx context.Context, s *SearchResponse, max int) ([]FetchResult, error) {
	if s == nil {
		return nil, nil
	}
	ids := s.Result
	if len(ids) > max {
		ids = ids[:max]
	}
	var all []FetchResult
	for i := 0; i < len(ids); i += FetchBatch {
		end := min(i+FetchBatch, len(ids))
		res, err := c.Fetch(ctx, s.ID, ids[i:end])
		if err != nil {
			return all, err
		}
		all = append(all, res...)
	}
	return all, nil
}

// Exchange runs a bulk-exchange query in league.
func (c *Client) Exchange(ctx context.Context, league string, req *ExchangeRequest) (*ExchangeResponse, error) {
	u := fmt.Sprintf("%s/api/trade2/exchange/%s/%s", c.base(), c.realm(), url.PathEscape(league))
	var out ExchangeResponse
	if err := c.do(ctx, PolicyExchange, "exchange", http.MethodPost, u, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SearchURL is the trade website page of a search.
func SearchURL(league, searchID string) string {
	return fmt.Sprintf("%s/trade2/search/poe2/%s/%s", DefaultBaseURL, url.PathEscape(league), url.PathEscape(searchID))
}

// ExchangeURL is the trade website page of a bulk-exchange query.
func ExchangeURL(league, queryID string) string {
	return fmt.Sprintf("%s/trade2/exchange/poe2/%s/%s", DefaultBaseURL, url.PathEscape(league), url.PathEscape(queryID))
}

// SearchURLForQuery opens a not-yet-run search on the website (?q=<query JSON>),
// for when the API search itself failed or was skipped.
func SearchURLForQuery(league string, req *SearchRequest) string {
	b, err := json.Marshal(struct {
		Query Query `json:"query"`
	}{req.Query})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s/trade2/search/poe2/%s?q=%s", DefaultBaseURL, url.PathEscape(league), url.QueryEscape(string(b)))
}

// maxBody caps response bodies (a fetch of 10 items is ~30 KB).
const maxBody = 8 << 20

func (c *Client) do(ctx context.Context, policy, endpoint, method, u string, body, out any) error {
	if c.Limiter != nil {
		if err := c.Limiter.Acquire(ctx, policy); err != nil {
			return err
		}
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("trade %s: encode request: %w", endpoint, err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return fmt.Errorf("trade %s: %w", endpoint, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if c.POESESSID != "" {
		req.AddCookie(&http.Cookie{Name: "POESESSID", Value: c.POESESSID})
	}
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("trade %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	if c.Limiter != nil {
		c.Limiter.Observe(policy, resp.Header, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return fmt.Errorf("trade %s: read response: %w", endpoint, err)
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		wait := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		if c.Limiter != nil {
			wait = c.Limiter.Wait(policy)
		}
		return &RateLimitError{Policy: policy, Wait: wait, Server: true}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		apiErr := &APIError{Endpoint: endpoint, Status: resp.StatusCode}
		var e struct {
			Error struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil && e.Error.Message != "" {
			apiErr.Code, apiErr.Message = e.Error.Code, e.Error.Message
		} else {
			apiErr.Message = strings.TrimSpace(string(truncate(data, 200)))
		}
		return apiErr
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("trade %s: decode response: %w", endpoint, err)
	}
	return nil
}

func truncate(b []byte, n int) []byte {
	if len(b) > n {
		return b[:n]
	}
	return b
}
