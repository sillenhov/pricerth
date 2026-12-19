package trade

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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
// disappeared since the search (null entries) or were sold or removed
// ("gone": true) are skipped.
//
// unreadable counts the listings of the answer that did not decode: they are left out, the
// others kept.
func (c *Client) Fetch(ctx context.Context, queryID string, ids []string) (res []FetchResult, unreadable int, err error) {
	if len(ids) == 0 {
		return nil, 0, nil
	}
	if len(ids) > FetchBatch {
		ids = ids[:FetchBatch]
	}
	u := fmt.Sprintf("%s/api/trade2/fetch/%s?query=%s", c.base(), strings.Join(ids, ","), url.QueryEscape(queryID))
	var out FetchResponse
	if err := c.do(ctx, PolicyFetch, "fetch", http.MethodGet, u, nil, &out); err != nil {
		return nil, 0, err
	}
	res = make([]FetchResult, 0, len(out.Result))
	for _, r := range out.Result {
		if r != nil && !r.Gone {
			r.Listing.Account.Name = SellerKey(r.Listing.Account.Name)
			res = append(res, *r)
		}
	}
	return res, out.Unreadable, nil
}

// SellerKey stands for a seller's account name wherever pricerth keeps or
// shows a seller: the first 8 bytes of the SHA-256 of the name (lower case,
// as the trade site's account names compare), in hex; "" for none. Client
// replaces every account name by it as soon as an answer is decoded.
func SellerKey(name string) string {
	if name == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(strings.ToLower(name)))
	return hex.EncodeToString(sum[:8])
}

// FetchFirst fetches the first max (≤ 20 for pricing) results of a search in
// batches of FetchBatch. The two pricing batches can run together when
// quota allows. Only a contiguous prefix is usable if a batch fails.
func (c *Client) FetchFirst(ctx context.Context, s *SearchResponse, max int) (all []FetchResult, unreadable int, err error) {
	if s == nil {
		return nil, 0, nil
	}
	ids := s.Result
	if len(ids) > max {
		ids = ids[:max]
	}
	if len(ids) > FetchBatch && len(ids) <= 2*FetchBatch && c.Limiter.canFetchPair() {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		var second []FetchResult
		var skipped int
		var secondErr error
		done := make(chan struct{})
		go func() {
			defer close(done)
			second, skipped, secondErr = c.Fetch(ctx, s.ID, ids[FetchBatch:])
		}()
		first, n, firstErr := c.Fetch(ctx, s.ID, ids[:FetchBatch])
		if firstErr != nil {
			cancel()
		}
		<-done
		if firstErr != nil {
			// A more expensive page alone would overstate the price.
			return nil, n, firstErr
		}
		return append(first, second...), n + skipped, secondErr
	}
	for i := 0; i < len(ids); i += FetchBatch {
		end := min(i+FetchBatch, len(ids))
		res, n, err := c.Fetch(ctx, s.ID, ids[i:end])
		unreadable += n
		if err != nil {
			return all, unreadable, err
		}
		all = append(all, res...)
	}
	return all, unreadable, nil
}

// Exchange runs a bulk-exchange query in league.
func (c *Client) Exchange(ctx context.Context, league string, req *ExchangeRequest) (*ExchangeResponse, error) {
	u := fmt.Sprintf("%s/api/trade2/exchange/%s/%s", c.base(), c.realm(), url.PathEscape(league))
	var out ExchangeResponse
	if err := c.do(ctx, PolicyExchange, "exchange", http.MethodPost, u, req, &out); err != nil {
		return nil, err
	}
	for _, r := range out.Result {
		if r != nil {
			r.Listing.Account.Name = SellerKey(r.Listing.Account.Name)
		}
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

// do sends one request and decodes its answer into out. An error from before
// the request went out matches ErrNotSent.
func (c *Client) do(ctx context.Context, policy, endpoint, method, u string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return notSent{fmt.Errorf("trade %s: encode request: %w", endpoint, err)}
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return notSent{fmt.Errorf("trade %s: %w", endpoint, err)}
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
	// The ticket is taken once the request is built, so that no early return leaves it in
	// flight.
	var ticket Ticket
	if c.Limiter != nil {
		t, err := c.Limiter.Acquire(ctx, policy)
		if err != nil {
			return notSent{err}
		}
		ticket = t
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		if c.Limiter != nil {
			c.Limiter.Observe(ticket, nil, 0) // no answer: it counts from now
		}
		return fmt.Errorf("trade %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	if c.Limiter != nil {
		c.Limiter.Observe(ticket, resp.Header, resp.StatusCode)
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
	if maintenanceStatus[resp.StatusCode] && isHTML(resp.Header.Get("Content-Type"), data) {
		gateway := (resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusGatewayTimeout) &&
			resp.Header.Get("Retry-After") == "" && !bytes.Contains(bytes.ToLower(data), []byte("maintenance"))
		return &MaintenanceError{Endpoint: endpoint, Status: resp.StatusCode, TemporaryGateway: gateway}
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

// isHTML reports whether an answer is an HTML page: its content type says
// so, or its body starts with "<".
func isHTML(contentType string, body []byte) bool {
	return strings.Contains(strings.ToLower(contentType), "text/html") || bytes.HasPrefix(bytes.TrimSpace(body), []byte("<"))
}

func truncate(b []byte, n int) []byte {
	if len(b) > n {
		return b[:n]
	}
	return b
}
