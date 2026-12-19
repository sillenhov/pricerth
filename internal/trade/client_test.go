package trade

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// recordedHeaders reads a curl -D header dump from testdata.
func recordedHeaders(t *testing.T, name string) (int, http.Header) {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := http.Header{}
	status := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "HTTP/") {
			f := strings.Fields(line)
			if len(f) >= 2 {
				status = atoi(f[1])
			}
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if ok {
			h.Add(strings.TrimSpace(k), strings.TrimSpace(v))
		}
	}
	return status, h
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// replay serves a recorded response (headers + body).
func replay(t *testing.T, hdrFile, bodyFile string) http.HandlerFunc {
	status, h := recordedHeaders(t, hdrFile)
	body := readTestdata(t, bodyFile)
	return func(w http.ResponseWriter, r *http.Request) {
		for k, vs := range h {
			if strings.EqualFold(k, "content-length") || strings.EqualFold(k, "content-encoding") {
				continue
			}
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(status)
		w.Write(body)
	}
}

func newTestClient(srv *httptest.Server, l *Limiter) *Client {
	c := NewClient(srv.Client(), "pricerth-test/1.0", "sess123", l)
	c.BaseURL = srv.URL
	return c
}

func TestClientSearch(t *testing.T) {
	var gotPath, gotUA, gotCookie, gotCT string
	var gotBody map[string]any
	rp := replay(t, "hdr_search.txt", "search_helmets.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		gotUA = r.Header.Get("User-Agent")
		gotCT = r.Header.Get("Content-Type")
		if c, err := r.Cookie("POESESSID"); err == nil {
			gotCookie = c.Value
		}
		json.NewDecoder(r.Body).Decode(&gotBody)
		rp(w, r)
	}))
	defer srv.Close()
	clk := newFakeClock()
	l := NewLimiter(t.TempDir(), clk)
	c := newTestClient(srv, l)

	req := &SearchRequest{Query: Query{Status: &Option{Option: StatusOnline}, Type: "Wicker Tiara"}, Sort: Sort{Price: "asc"}}
	res, err := c.Search(context.Background(), "Conquerors of Wraeclast", req)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/trade2/search/poe2/Conquerors%20of%20Wraeclast" {
		t.Errorf("path = %q", gotPath)
	}
	if gotUA != "pricerth-test/1.0" || gotCookie != "sess123" || gotCT != "application/json" {
		t.Errorf("headers: ua=%q cookie=%q ct=%q", gotUA, gotCookie, gotCT)
	}
	if q, _ := gotBody["query"].(map[string]any); q["type"] != "Wicker Tiara" {
		t.Errorf("body = %v", gotBody)
	}
	if res.Total != 10000 || len(res.Result) != 100 || res.ID == "" {
		t.Errorf("response: total=%d results=%d id=%q", res.Total, len(res.Result), res.ID)
	}
	// The recorded headers (2 hits per window, one more than we sent) were
	// recorded: two more searches fit, the third must wait.
	if w := l.Wait(PolicySearch); w != 0 {
		t.Errorf("wait after one search = %v", w)
	}
	for i := 0; i < 2; i++ {
		if _, err := l.Acquire(context.Background(), PolicySearch); err != nil {
			t.Fatal(err)
		}
	}
	if w := l.Wait(PolicySearch); w != 10*time.Second+LimiterPad {
		t.Errorf("wait after server-observed hits = %v, want 10.4s", w)
	}
}

func TestClientFetchFirstTwoBatches(t *testing.T) {
	paths := make(chan string, 2)
	rp := replay(t, "hdr_fetch.txt", "fetch_helmets.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths <- r.URL.Path + "?" + r.URL.RawQuery
		rp(w, r)
	}))
	defer srv.Close()
	c := newTestClient(srv, NewLimiter("", newFakeClock()))

	var s SearchResponse
	if err := json.Unmarshal(readTestdata(t, "search_helmets.json"), &s); err != nil {
		t.Fatal(err)
	}
	res, _, err := c.FetchFirst(context.Background(), &s, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 {
		t.Fatalf("fetch calls = %d, want 2", len(paths))
	}
	if len(res) != 20 {
		t.Fatalf("results = %d, want 20 (2 x 10 recorded)", len(res))
	}
	got := []string{<-paths, <-paths}
	for _, batch := range [][]string{s.Result[:10], s.Result[10:20]} {
		if !slices.Contains(got, "/api/trade2/fetch/"+strings.Join(batch, ",")+"?query="+url.QueryEscape(s.ID)) {
			t.Error("missing fetch batch")
		}
	}
	p := res[0].Listing.Price
	if p == nil || p.Amount != 1 || p.Currency != "alch" {
		t.Errorf("first price = %+v", p)
	}
}

func TestFetchFirstOverlapsPagesAndPreservesCheapestFirst(t *testing.T) {
	s := &SearchResponse{ID: "test", Result: strings.Split("a,b,c,d,e,f,g,h,i,j,k", ",")}
	for _, fail := range []string{"", "first", "second"} {
		t.Run("fail-"+fail, func(t *testing.T) {
			second := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				page := "first"
				if strings.HasSuffix(r.URL.Path, "/k") {
					page = "second"
					defer close(second)
				} else {
					select {
					case <-second:
					case <-r.Context().Done():
						return
					}
				}
				if page == fail {
					http.Error(w, "unavailable", http.StatusServiceUnavailable)
					return
				}
				io.WriteString(w, `{"result":[{"id":"`+page+`"}]}`)
			}))
			defer server.Close()
			l := NewLimiter("", newFakeClock())
			c := newTestClient(server, l)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			got, _, err := c.FetchFirst(ctx, s, 20)
			if ctx.Err() != nil || (err != nil) != (fail != "") {
				t.Fatalf("fetch failed: %v, context %v", err, ctx.Err())
			}
			want := map[string]int{"": 2, "second": 1, "first": 0}[fail]
			if len(got) != want || want > 0 && got[0].ID != "first" || want == 2 && got[1].ID != "second" {
				t.Fatalf("lost price order or used an incomplete prefix: %v", got)
			}
			if n := len(l.mem.policy(PolicyFetch).Requests); n != 2 {
				t.Fatalf("counted %d requests, want 2", n)
			}
		})
	}
}

func TestFetchFirstLimitedQuotaPrefersCheaperPage(t *testing.T) {
	l := NewLimiter("", newFakeClock())
	l.mem.policy(PolicyFetch).Rules = map[string]string{"Ip": "2:60:60"} // one free after headroom
	if l.canFetchPair() || !l.CanAcquireNow(PolicyFetch) {
		t.Fatal("pair check must keep the last slot for the first page")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/k") {
			t.Error("sent the more expensive page")
		}
		io.WriteString(w, `{"result":[{"id":"first"}]}`)
	}))
	defer server.Close()
	c := newTestClient(server, l)
	s := &SearchResponse{ID: "test", Result: strings.Split("a,b,c,d,e,f,g,h,i,j,k", ",")}
	got, _, err := c.FetchFirst(context.Background(), s, 20)
	var limit *RateLimitError
	if !errors.As(err, &limit) || len(got) != 1 || got[0].ID != "first" {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestClientFetchSkipsNullEntries(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"result":[null,{"id":"a","listing":{"price":{"type":"~b/o","amount":2,"currency":"divine"}},"item":{"name":"X"}}]}`)
	}))
	defer srv.Close()
	c := newTestClient(srv, nil)
	res, _, err := c.Fetch(context.Background(), "q", []string{"x", "a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].ID != "a" {
		t.Fatalf("res = %+v", res)
	}
}

// Sold or removed listings come back with "gone": true; they are not
// listings.
func TestClientFetchSkipsGoneEntries(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"result":[`+
			`{"id":"sold","gone":true,"listing":{"price":{"type":"~b/o","amount":1,"currency":"divine"}},"item":{"name":"X"}},`+
			`{"id":"live","listing":{"price":{"type":"~b/o","amount":2,"currency":"divine"}},"item":{"name":"Y"}}]}`)
	}))
	defer srv.Close()
	c := newTestClient(srv, nil)
	res, _, err := c.Fetch(context.Background(), "q", []string{"sold", "live"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].ID != "live" {
		t.Fatalf("res = %+v", res)
	}
}

func TestClient429IsRecorded(t *testing.T) {
	var calls int32
	rp := replay(t, "hdr_429.txt", "resp_429.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		rp(w, r)
	}))
	defer srv.Close()
	clk := newFakeClock()
	l := NewLimiter(t.TempDir(), clk)
	c := newTestClient(srv, l)

	_, err := c.Search(context.Background(), "Standard", &SearchRequest{})
	var rl *RateLimitError
	if !errors.As(err, &rl) || !rl.Server || rl.Wait != 382*time.Second {
		t.Fatalf("want server RateLimitError 382s, got %#v", err)
	}
	// The next search fails fast without touching the server.
	_, err = c.Search(context.Background(), "Standard", &SearchRequest{})
	if !errors.As(err, &rl) || rl.Server {
		t.Fatalf("want client-side RateLimitError, got %v", err)
	}
	if calls != 1 {
		t.Fatalf("server calls = %d, want 1", calls)
	}
}

// B3-M1: an error says whether the request went out. Held back by the
// limiter or by a context that ended first: ErrNotSent (the RateLimitError
// and the context error still match). Answered by the server (429, 503) or
// failed on the way: not ErrNotSent.
func TestClientNotSent(t *testing.T) {
	var calls int32
	rp := replay(t, "hdr_429.txt", "resp_429.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		rp(w, r)
	}))
	defer srv.Close()
	c := newTestClient(srv, NewLimiter(t.TempDir(), newFakeClock()))
	_, err := c.Search(context.Background(), "Standard", &SearchRequest{})
	var rl *RateLimitError
	if !errors.As(err, &rl) || !rl.Server || errors.Is(err, ErrNotSent) {
		t.Errorf("a 429 was sent: %v", err)
	}
	_, err = c.Search(context.Background(), "Standard", &SearchRequest{})
	if !errors.As(err, &rl) || rl.Server || !errors.Is(err, ErrNotSent) || err.Error() != rl.Error() {
		t.Errorf("held back by the limiter: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = newTestClient(srv, NewLimiter(t.TempDir(), newFakeClock())).Search(ctx, "Standard", &SearchRequest{})
	if !errors.Is(err, context.Canceled) || !errors.Is(err, ErrNotSent) {
		t.Errorf("cancelled before: %v", err)
	}
	if calls != 1 {
		t.Errorf("server calls = %d, want 1", calls)
	}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, `{"error":{"code":1,"message":"Service unavailable"}}`)
	}))
	defer down.Close()
	if _, err := newTestClient(down, nil).Search(context.Background(), "Standard", &SearchRequest{}); err == nil || errors.Is(err, ErrNotSent) {
		t.Errorf("a 503 was sent: %v", err)
	}
}

func TestClientBadQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write(readTestdata(t, "resp_400_socket_filters.json"))
	}))
	defer srv.Close()
	c := newTestClient(srv, nil)
	_, err := c.Search(context.Background(), "Standard", &SearchRequest{})
	if !errors.Is(err, ErrBadQuery) {
		t.Fatalf("want ErrBadQuery, got %v", err)
	}
	var ae *APIError
	if !errors.As(err, &ae) || ae.Message != "Unknown filter group: socket_filters" || ae.Code != 2 {
		t.Fatalf("APIError = %+v", ae)
	}
	if !strings.Contains(err.Error(), "socket_filters") {
		t.Errorf("Error() = %q", err)
	}
}

func TestClientServerErrorIsNotBadQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, `{"error":{"code":1,"message":"Service unavailable"}}`)
	}))
	defer srv.Close()
	_, err := newTestClient(srv, nil).Search(context.Background(), "Standard", &SearchRequest{})
	var ae *APIError
	var me *MaintenanceError
	if !errors.As(err, &ae) || ae.Status != 503 || errors.Is(err, ErrBadQuery) || errors.As(err, &me) {
		t.Fatalf("err = %v", err)
	}
}

// An HTML page with status 405, 502, 503 or 504 (the site's maintenance:
// POST search answered "405 Not Allowed" from openresty, GET endpoints 503)
// is a *MaintenanceError whose message carries no body; another status with
// an HTML page stays an *APIError.
func TestClientMaintenance(t *testing.T) {
	const page = `<html>\r\n<head><title>405 Not Allowed</title></head>\r\n<body>\r\n<center><h1>405 Not Allowed</h1></center>\r\n<hr><center>openresty</center>\r\n</body>\r\n</html>`
	for _, c := range []struct {
		name   string
		status int
		ctype  string
		call   func(*Client) error
		want   bool
	}{
		{"search 405", 405, "text/html", func(c *Client) error {
			_, err := c.Search(context.Background(), "Standard", &SearchRequest{})
			return err
		}, true},
		{"fetch 503", 503, "text/html; charset=utf-8", func(c *Client) error { _, _, err := c.Fetch(context.Background(), "Q", []string{"a"}); return err }, true},
		{"exchange 502 without a content type", 502, "", func(c *Client) error {
			_, err := c.Exchange(context.Background(), "Standard", &ExchangeRequest{})
			return err
		}, true},
		{"search 504", 504, "text/html", func(c *Client) error {
			_, err := c.Search(context.Background(), "Standard", &SearchRequest{})
			return err
		}, true},
		{"search 500", 500, "text/html", func(c *Client) error {
			_, err := c.Search(context.Background(), "Standard", &SearchRequest{})
			return err
		}, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if c.ctype != "" {
				w.Header().Set("Content-Type", c.ctype)
			}
			w.WriteHeader(c.status)
			io.WriteString(w, page)
		}))
		err := c.call(newTestClient(srv, nil))
		srv.Close()
		var me *MaintenanceError
		if got := errors.As(err, &me); got != c.want {
			t.Errorf("%s: err = %v (%T), maintenance %v", c.name, err, err, got)
			continue
		}
		if c.want && (me.Status != c.status || strings.Contains(err.Error(), "openresty") || strings.Contains(err.Error(), "<") || errors.Is(err, ErrBadQuery)) {
			t.Errorf("%s: %+v %q", c.name, me, err)
		}
	}
}

func TestClientExchange(t *testing.T) {
	var gotPath string
	var gotBody ExchangeRequest
	rp := replay(t, "hdr_exchange.txt", "exchange_exalted_divine.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		json.NewDecoder(r.Body).Decode(&gotBody)
		rp(w, r)
	}))
	defer srv.Close()
	c := newTestClient(srv, NewLimiter("", newFakeClock()))
	res, err := c.Exchange(context.Background(), "Conquerors of Wraeclast", NewExchangeRequest("exalted", "divine"))
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/trade2/exchange/poe2/Conquerors%20of%20Wraeclast" {
		t.Errorf("path = %q", gotPath)
	}
	if gotBody.Engine != "new" || gotBody.Query.Status.Option != "online" || gotBody.Sort.Have != "asc" ||
		gotBody.Query.Have[0] != "exalted" || gotBody.Query.Want[0] != "divine" {
		t.Errorf("body = %+v", gotBody)
	}
	if res.Total != 11 || len(res.Result) != 11 {
		t.Fatalf("total=%d results=%d", res.Total, len(res.Result))
	}
	for _, r := range res.Result {
		o := r.Listing.Offers[0]
		if o.Exchange.Currency != "exalted" || o.Item.Currency != "divine" || o.Item.Amount != 1 {
			t.Fatalf("offer = %+v", o)
		}
	}
}

func TestExchangeResultsEmptyArray(t *testing.T) {
	var r ExchangeResponse
	if err := json.Unmarshal([]byte(`{"id":"x","total":0,"result":[]}`), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Result) != 0 {
		t.Fatalf("result = %v", r.Result)
	}
}

func TestURLs(t *testing.T) {
	if got := SearchURL("Conquerors of Wraeclast", "abc"); got != "https://www.pathofexile.com/trade2/search/poe2/Conquerors%20of%20Wraeclast/abc" {
		t.Errorf("SearchURL = %q", got)
	}
	if got := ExchangeURL("Standard", "q1"); got != "https://www.pathofexile.com/trade2/exchange/poe2/Standard/q1" {
		t.Errorf("ExchangeURL = %q", got)
	}
	u := SearchURLForQuery("Standard", &SearchRequest{Query: Query{Type: "Archon Crown"}})
	pu, err := url.Parse(u)
	if err != nil || pu.Path != "/trade2/search/poe2/Standard" || pu.Query().Get("q") != `{"query":{"type":"Archon Crown"}}` {
		t.Errorf("SearchURLForQuery = %q", u)
	}
}

// The divine→exalted market (recorded) is mostly 1:1 junk offers behind two
// real ones, which is why the Exalted Orb is priced from the inverse market.
func TestExchangeRecordedDivineToExalted(t *testing.T) {
	var r ExchangeResponse
	if err := json.Unmarshal(readTestdata(t, "exchange_divine_exalted.json"), &r); err != nil {
		t.Fatal(err)
	}
	if r.Total != 18 || len(r.Result) != 18 {
		t.Fatalf("total=%d results=%d", r.Total, len(r.Result))
	}
	junk := 0
	for _, res := range r.Result {
		o := res.Listing.Offers[0]
		if o.Exchange.Currency != "divine" || o.Item.Currency != "exalted" {
			t.Fatalf("offer = %+v", o)
		}
		if o.Item.Amount == 1 {
			junk++
		}
	}
	if junk != 16 {
		t.Errorf("1:1 offers = %d, want 16", junk)
	}
}

func TestItemDetailsSkipsNullMods(t *testing.T) {
	var d ItemDetails
	in := `{"baseType":"X","explicitMods":[null,"+5 to Spirit",{"description":""},{"description":"+1 to Level","hash":"stat.explicit.stat_1"}]}`
	if err := json.Unmarshal([]byte(in), &d); err != nil {
		t.Fatal(err)
	}
	got := d.Mods["explicitMods"]
	if len(got) != 2 || got[0].Description != "+5 to Spirit" || got[1].Hash != "stat.explicit.stat_1" {
		t.Errorf("mods = %+v", got)
	}
}

// The seller's account name is replaced by SellerKey as soon as a fetch or
// an exchange answer is decoded: no name leaves the client.
func TestClientSellerKey(t *testing.T) {
	if k := SellerKey("Some_Seller#1234"); len(k) != 16 || k != SellerKey("some_seller#1234") || k == SellerKey("Other#1") || SellerKey("") != "" {
		t.Fatalf("SellerKey = %q", k)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/fetch/") {
			io.WriteString(w, `{"result":[{"id":"a","listing":{"account":{"name":"Some_Seller#1234"},"price":{"type":"~b/o","amount":1,"currency":"divine"}},"item":{"name":"X"}}]}`)
			return
		}
		io.WriteString(w, `{"id":"E","total":1,"result":{"x":{"id":"x","listing":{"account":{"name":"Some_Seller#1234"},"offers":[]}}}}`)
	}))
	defer srv.Close()
	c := newTestClient(srv, nil)
	res, _, err := c.Fetch(context.Background(), "q", []string{"a"})
	if err != nil || len(res) != 1 || res[0].Listing.Account.Name != SellerKey("Some_Seller#1234") {
		t.Fatalf("fetch: %+v %v", res, err)
	}
	ex, err := c.Exchange(context.Background(), "Standard", &ExchangeRequest{})
	if err != nil || ex.Result["x"].Listing.Account.Name != SellerKey("Some_Seller#1234") {
		t.Fatalf("exchange: %+v %v", ex, err)
	}
}
