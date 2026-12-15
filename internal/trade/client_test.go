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
		if err := l.Acquire(context.Background(), PolicySearch); err != nil {
			t.Fatal(err)
		}
	}
	if w := l.Wait(PolicySearch); w != 10*time.Second {
		t.Errorf("wait after server-observed hits = %v, want 10s", w)
	}
}

func TestClientFetchFirstTwoBatches(t *testing.T) {
	var calls int32
	var paths []string
	rp := replay(t, "hdr_fetch.txt", "fetch_helmets.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		rp(w, r)
	}))
	defer srv.Close()
	c := newTestClient(srv, NewLimiter("", newFakeClock()))

	var s SearchResponse
	if err := json.Unmarshal(readTestdata(t, "search_helmets.json"), &s); err != nil {
		t.Fatal(err)
	}
	res, err := c.FetchFirst(context.Background(), &s, 20)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("fetch calls = %d, want 2", calls)
	}
	if len(res) != 20 {
		t.Fatalf("results = %d, want 20 (2 x 10 recorded)", len(res))
	}
	first := strings.Join(s.Result[:10], ",")
	if paths[0] != "/api/trade2/fetch/"+first+"?query="+url.QueryEscape(s.ID) {
		t.Errorf("first fetch = %q", paths[0])
	}
	p := res[0].Listing.Price
	if p == nil || p.Amount != 1 || p.Currency != "alch" {
		t.Errorf("first price = %+v", p)
	}
}

func TestClientFetchSkipsNullEntries(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"result":[null,{"id":"a","listing":{"price":{"type":"~b/o","amount":2,"currency":"divine"}},"item":{"name":"X"}}]}`)
	}))
	defer srv.Close()
	c := newTestClient(srv, nil)
	res, err := c.Fetch(context.Background(), "q", []string{"x", "a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].ID != "a" {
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
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, "<html>maintenance</html>")
	}))
	defer srv.Close()
	_, err := newTestClient(srv, nil).Search(context.Background(), "Standard", &SearchRequest{})
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 503 || errors.Is(err, ErrBadQuery) {
		t.Fatalf("err = %v", err)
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
