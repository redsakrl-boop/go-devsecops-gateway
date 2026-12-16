package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type limiter struct {
	mu        sync.Mutex
	start     time.Time
	used, max int
}

func (l *limiter) allow(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.start) >= time.Second {
		l.start = now
		l.used = 0
	}
	if l.used >= l.max {
		return false
	}
	l.used++
	return true
}
func valid(raw string, key []byte) bool {
	s, ok := strings.CutPrefix(raw, "Bearer ")
	if !ok {
		return false
	}
	c := new(jwt.RegisteredClaims)
	t, err := jwt.ParseWithClaims(s, c, func(*jwt.Token) (any, error) { return key, nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("lab"), jwt.WithAudience("gateway"), jwt.WithExpirationRequired())
	return err == nil && t.Valid && c.Subject != ""
}
func proxy(addresses string, timeout time.Duration) http.Handler {
	var urls []*url.URL
	for _, a := range strings.Split(addresses, ",") {
		u, e := url.Parse(a)
		if e != nil || u.Scheme != "http" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			panic("invalid service address")
		}
		urls = append(urls, u)
	}
	var seq atomic.Uint64
	return &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(urls[(seq.Add(1)-1)%uint64(len(urls))])
		p.Out.Header = http.Header{"Content-Type": p.In.Header.Values("Content-Type")}
	}, Transport: &http.Transport{ResponseHeaderTimeout: timeout, MaxConnsPerHost: 32, IdleConnTimeout: 30 * time.Second},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, e error) { http.Error(w, "upstream unavailable", 502) }}
}
func gateway(key []byte, cat, orders string, max int, timeout time.Duration) http.Handler {
	if len(key) < 32 || max < 1 {
		panic("invalid JWT key or limit")
	}
	routes := map[string]http.Handler{"/catalog": proxy(cat, timeout), "/orders": proxy(orders, timeout)}
	l := limiter{max: max}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, ok := routes[r.URL.EscapedPath()]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if !l.allow(time.Now()) {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "slow down", 429)
			return
		}
		if !valid(r.Header.Get("Authorization"), key) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", 401)
			return
		}
		if r.Method != "GET" && r.Method != "POST" {
			http.Error(w, "method", 405)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		h.ServeHTTP(w, r.WithContext(ctx))
	})
}
func backend(role string) http.Handler {
	m := http.NewServeMux()
	if role == "catalog" {
		m.HandleFunc("GET /catalog", func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{"sku": "book", "price": 120})
		})
	} else if role == "orders" {
		m.HandleFunc("POST /orders", func(w http.ResponseWriter, r *http.Request) {
			var o struct {
				SKU      string
				Quantity int
			}
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			d.DisallowUnknownFields()
			if d.Decode(&o) != nil || o.SKU != "book" || o.Quantity < 1 || o.Quantity > 100 || d.Decode(new(any)) != io.EOF {
				http.Error(w, "invalid order", 400)
				return
			}
			w.WriteHeader(201)
			json.NewEncoder(w).Encode(map[string]int{"total": 120 * o.Quantity})
		})
	} else {
		panic("unknown role")
	}
	return m
}

type record struct {
	http.ResponseWriter
	code int
}

func (w *record) WriteHeader(code int)        { w.code = code; w.ResponseWriter.WriteHeader(code) }
func (w *record) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func observe(h http.Handler) http.Handler {
	var count, errors atomic.Uint64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("Cache-Control", "no-store")
		path := r.URL.EscapedPath()
		switch path {
		case "/health", "/ready":
			fmt.Fprintln(w, "ok")
			return
		case "/metrics":
			fmt.Fprintf(w, "gateway_requests_total %d\ngateway_errors_total %d\n", count.Load(), errors.Load())
			return
		case "/orders", "/catalog":
		default:
			path = "unknown"
		}
		rw := &record{w, 200}
		count.Add(1)
		w.Header().Set("Content-Type", "application/json")
		h.ServeHTTP(rw, r)
		if rw.code >= 400 {
			errors.Add(1)
		}
		slog.Info("request", "route", path, "status", rw.code)
	})
}
func env(k, v string) string {
	if s := os.Getenv(k); s != "" {
		return s
	}
	return v
}
func main() {
	role := env("ROLE", "gateway")
	var h http.Handler
	if role == "gateway" {
		max, _ := strconv.Atoi(env("RPS", "50"))
		h = gateway([]byte(os.Getenv("JWT_KEY")), env("CATALOG", "http://catalog:8080"), env("ORDERS", "http://orders:8080"), max, 3*time.Second)
	} else {
		h = backend(role)
	}
	s := http.Server{Addr: env("ADDR", "127.0.0.1:8080"), Handler: observe(h), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 6 * time.Second, WriteTimeout: 8 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	if role == "gateway" {
		s.Protocols = new(http.Protocols)
		s.Protocols.SetHTTP1(true)
		s.Protocols.SetUnencryptedHTTP2(true)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	go func() {
		if e := s.ListenAndServe(); e != nil && e != http.ErrServerClosed {
			slog.Error("listen failed")
			os.Exit(1)
		}
	}()
	<-ctx.Done()
	drain, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	s.Shutdown(drain)
}
