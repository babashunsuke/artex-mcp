package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeArtex issues token "t<n>" on the n-th login; validToken is the only token
// the data endpoint accepts, so a test can expire the current one.
type fakeArtex struct {
	logins     atomic.Int32
	validToken atomic.Value // string
	password   string
	lastQuery  atomic.Value // string
}

func (f *fakeArtex) handler(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Username, Password string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Username != "ARTEX" || req.Password != f.password {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":"bad credentials"}`))
			return
		}
		n := f.logins.Add(1)
		tok := "t" + string(rune('0'+n))
		f.validToken.Store(tok)
		_ = json.NewEncoder(w).Encode(map[string]string{"token": tok})
	})
	mux.HandleFunc("GET /api/tasks", func(w http.ResponseWriter, r *http.Request) {
		f.lastQuery.Store(r.URL.RawQuery)
		if r.Header.Get("Authorization") != "Bearer "+f.validToken.Load().(string) {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":"token invalid"}`))
			return
		}
		_, _ = w.Write([]byte(`{"tasks":[{"id":"7","exploration_id":12345678901234567}]}`))
	})
	return mux
}

func newFake(t *testing.T) (*fakeArtex, *Client) {
	t.Helper()
	f := &fakeArtex{password: "pw"}
	f.validToken.Store("")
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL, "ARTEX", "pw", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return f, c
}

func TestLazyLoginAndTokenReuse(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if _, err := c.GetJSON(ctx, "/api/tasks", nil); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if got := f.logins.Load(); got != 1 {
		t.Fatalf("logins = %d, want 1", got)
	}
}

func TestReloginOn401(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	if _, err := c.GetJSON(ctx, "/api/tasks", nil); err != nil {
		t.Fatal(err)
	}
	// The server rotates its key: t1 is now rejected, and the token the next
	// login issues (t2) is the one it accepts.
	f.validToken.Store("t2")
	if _, err := c.GetJSON(ctx, "/api/tasks", nil); err != nil {
		t.Fatalf("after expiry: %v", err)
	}
	if got := f.logins.Load(); got != 2 {
		t.Fatalf("logins = %d, want 2", got)
	}
}

func TestLoginFailureIsReported(t *testing.T) {
	f, c := newFake(t)
	c.password = "wrong"
	_, err := c.GetJSON(context.Background(), "/api/tasks", nil)
	if err == nil || !strings.Contains(err.Error(), "login failed (HTTP 401: bad credentials)") {
		t.Fatalf("err = %v", err)
	}
	if got := f.logins.Load(); got != 0 {
		t.Fatalf("logins = %d, want 0", got)
	}
}

func TestQuerySkipsEmptyValuesAndKeepsBigInts(t *testing.T) {
	f, c := newFake(t)
	q := Query{}.Str("a", "x y").Str("empty", " ").Int("zero", 0).Int("n", 3).IntAlways("page", 0)
	v, err := c.GetJSON(context.Background(), "/api/tasks", q)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.lastQuery.Load().(string); got != "a=x+y&n=3&page=0" {
		t.Fatalf("query = %q", got)
	}
	id := v.(map[string]any)["tasks"].([]any)[0].(map[string]any)["exploration_id"]
	if id.(json.Number).String() != "12345678901234567" {
		t.Fatalf("big int lost precision: %v", id)
	}
}

func TestAPIErrorCarriesArtexMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/auth/login" {
			_, _ = w.Write([]byte(`{"token":"t"}`))
			return
		}
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":"task not found"}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "ARTEX", "pw", time.Second)
	_, err := c.GetJSON(context.Background(), "/api/tasks/9", nil)
	if !IsStatus(err, 404) || !strings.Contains(err.Error(), "task not found") {
		t.Fatalf("err = %v", err)
	}
}
