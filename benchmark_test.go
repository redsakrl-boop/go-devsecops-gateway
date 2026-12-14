package main

import (
	"crypto/rand"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// BenchmarkCatalog measures a signed GET over two loopback HTTP connections.
// A high process limit and a discard sink isolate request service time.
func BenchmarkCatalog(b *testing.B) {
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer slog.SetDefault(old)
	key := make([]byte, 32)
	rand.Read(key)
	auth := token(key, time.Hour, jwt.SigningMethodHS256)
	backendServer := httptest.NewServer(observe(backend("catalog")))
	defer backendServer.Close()
	server := httptest.NewServer(observe(gateway(key, backendServer.URL, backendServer.URL, 10000000, time.Second)))
	defer server.Close()
	client := server.Client()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			req, _ := http.NewRequest("GET", server.URL+"/catalog", nil)
			req.Header.Set("Authorization", auth)
			r, err := client.Do(req)
			if err != nil {
				b.Error(err)
				return
			}
			_, err = io.Copy(io.Discard, r.Body)
			r.Body.Close()
			if err != nil || r.StatusCode != 200 {
				b.Error(r.StatusCode, err)
				return
			}
		}
	})
	b.StopTimer()
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "req/s")
}
