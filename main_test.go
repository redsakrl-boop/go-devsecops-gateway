package main

import (
	"crypto/rand"
	"github.com/golang-jwt/jwt/v5"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func token(key []byte, ttl time.Duration, alg jwt.SigningMethod) string {
	t := jwt.NewWithClaims(alg, jwt.MapClaims{"sub": "student", "iss": "lab", "aud": "gateway", "exp": time.Now().Add(ttl).Unix()})
	s, e := t.SignedString(key)
	if e != nil {
		panic(e)
	}
	return "Bearer " + s
}
func TestGatewayHTTP2(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)
	c := httptest.NewServer(observe(backend("catalog")))
	defer c.Close()
	o := httptest.NewServer(observe(backend("orders")))
	defer o.Close()
	s := httptest.NewUnstartedServer(observe(gateway(key, c.URL, o.URL, 9, time.Second)))
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()
	good := token(key, time.Minute, jwt.SigningMethodHS256)
	for _, x := range []struct {
		name, path, auth, method, body string
		status                         int
		want                           string
	}{
		{"health", "/health", "", "GET", "", 200, "ok"},
		{"missing", "/catalog", "", "GET", "", 401, ""},
		{"malformed", "/catalog", "Bearer bad", "GET", "", 401, ""},
		{"expired", "/catalog", token(key, -time.Minute, jwt.SigningMethodHS256), "GET", "", 401, ""},
		{"forged", "/catalog", token(make([]byte, 32), time.Minute, jwt.SigningMethodHS256), "GET", "", 401, ""},
		{"algorithm", "/catalog", token(key, time.Minute, jwt.SigningMethodHS384), "GET", "", 401, ""},
		{"catalog", "/catalog", good, "GET", "", 200, "book"},
		{"orders", "/orders", good, "POST", `{"sku":"book","quantity":2}`, 201, "240"},
		{"invalid", "/orders", good, "POST", "{}", 400, ""},
		{"method", "/orders", good, "GET", "", 405, ""},
		{"limit", "/catalog", good, "GET", "", 429, ""},
		{"unknown", "/admin", good, "GET", "", 404, ""},
		{"metrics", "/metrics", "", "GET", "", 200, "gateway_requests_total 11"},
	} {
		t.Run(x.name, func(t *testing.T) {
			r, _ := http.NewRequest(x.method, s.URL+x.path, strings.NewReader(x.body))
			r.Header.Set("Authorization", x.auth)
			resp, e := s.Client().Do(r)
			if e != nil {
				t.Fatal(e)
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			t.Log(resp.Proto, resp.StatusCode, string(b))
			if resp.ProtoMajor != 2 || resp.StatusCode != x.status || !strings.Contains(string(b), x.want) {
				t.Fail()
			}
		})
	}
}
func TestRoundRobin(t *testing.T) {
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization")+r.Header.Get("X-Forwarded-For") != "" {
			t.Error("headers")
		}
		w.WriteHeader(201)
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(202) }))
	defer b.Close()
	h := proxy(a.URL+","+b.URL, time.Second)
	for _, code := range []int{201, 202, 201} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Authorization", "private")
		r.Header.Set("X-Forwarded-For", "dummy")
		h.ServeHTTP(w, r)
		t.Log(w.Code)
		if w.Code != code {
			t.Fail()
		}
	}
}
func TestTimeout(t *testing.T) {
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(time.Millisecond * 100) }))
	defer a.Close()
	w := httptest.NewRecorder()
	proxy(a.URL, time.Millisecond*10).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 502 {
		t.Fail()
	}
}
func TestReset(t *testing.T) {
	l := limiter{max: 1}
	now := time.Now()
	if !l.allow(now) || l.allow(now) || !l.allow(now.Add(time.Second)) {
		t.Fail()
	}
}

func TestHealthHeaders(t *testing.T) {
	w := httptest.NewRecorder()
	observe(backend("catalog")).ServeHTTP(w, httptest.NewRequest("GET", "/health", nil))
	if w.Code != 200 || w.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing response policy")
	}
}
