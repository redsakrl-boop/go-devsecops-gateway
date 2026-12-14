package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestEndpoint(t *testing.T) {
	raw := make([]byte, 32)
	rand.Read(raw)
	key := hex.EncodeToString(raw)
	var calls, patch atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != path || r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("wrong target or credentials")
			w.WriteHeader(403)
			return
		}
		if r.Method == "GET" {
			io.WriteString(w, `{"metadata":{"resourceVersion":"17","labels":{"demo":"allowed","access":"online"}},"status":{"containerStatuses":[{"name":"target","containerID":"containerd://0123456789abcdef"}]}}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		if r.Method != "PATCH" || !strings.Contains(string(b), "isolated") || !strings.Contains(string(b), "resourceVersion") {
			t.Error("invalid patch")
		}
		patch.Add(1)
	}))
	defer mock.Close()
	h := &responder{client: mock.Client(), api: mock.URL, token: func() (string, error) { return key, nil }, auth: key, dry: true}
	e := event{Rule: "Lab shell", Source: "syscall", Time: time.Now(), Fields: map[string]any{"k8s.ns.name": "incident-lab", "k8s.pod.name": "target", "container.id": "0123456789ab"}}
	check := func(auth string, status int) {
		b, _ := json.Marshal(e)
		r := httptest.NewRequest("POST", "/events", bytes.NewReader(b))
		r.Header.Set("X-Lab-Key", auth)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		t.Log("status", w.Code, "API calls", calls.Load(), "patches", patch.Load())
		if w.Code != status {
			t.Fatal(status)
		}
	}
	check("", 401)
	e.Fields["k8s.ns.name"] = "kube-system"
	check(key, 422)
	e.Fields["k8s.ns.name"] = "incident-lab"
	e.Time = time.Now().Add(-2 * time.Minute)
	check(key, 422)
	if calls.Load() != 0 {
		t.Fatal("unexpected API call")
	}
	e.Time = time.Now()
	e.Fields["container.id"] = "aaaaaaaaaaaa"
	check(key, 409)
	e.Fields["container.id"] = "0123456789ab"
	check(key, 202)
	if patch.Load() != 0 {
		t.Fatal("dry run wrote")
	}
	h.dry = false
	check(key, 204)
	check(key, 204)
	if patch.Load() != 1 || calls.Load() != 4 {
		t.Fatal("duplicate")
	}
}
