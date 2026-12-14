// Responder is restricted to a single disposable pod in a dedicated namespace.
package main

import (
	"bytes"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const path = "/api/v1/namespaces/incident-lab/pods/target"
const sa = "/var/run/secrets/kubernetes.io/serviceaccount/"

type responder struct {
	client    *http.Client
	api, auth string
	token     func() (string, error)
	dry       bool
	mu        sync.Mutex
	last      time.Time
}
type event struct {
	Rule, Source string
	Time         time.Time
	Fields       map[string]any `json:"output_fields"`
}
type pod struct {
	Metadata struct {
		Labels          map[string]string
		ResourceVersion string
	}
	Status struct {
		ContainerStatuses []struct{ Name, ContainerID string }
	}
}

func (s *responder) request(r *http.Request, method string, b []byte) (*http.Response, error) {
	token, err := s.token()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(r.Context(), method, s.api+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if method == "PATCH" {
		req.Header.Set("Content-Type", "application/json-patch+json")
	}
	return s.client.Do(req)
}
func (s *responder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.URL.Path != "/events" {
		http.NotFound(w, r)
		return
	}
	if len(s.auth) < 32 || subtle.ConstantTimeCompare([]byte(s.auth), []byte(r.Header.Get("X-Lab-Key"))) != 1 {
		log.Print("rejected auth")
		w.WriteHeader(401)
		return
	}
	var e event
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
	if d.Decode(&e) != nil || d.Decode(new(any)) != io.EOF {
		w.WriteHeader(400)
		return
	}
	id, _ := e.Fields["container.id"].(string)
	if e.Source != "syscall" || e.Rule != "Lab shell" || e.Fields["k8s.ns.name"] != "incident-lab" || e.Fields["k8s.pod.name"] != "target" || len(id) < 12 || time.Since(e.Time) > time.Minute || time.Until(e.Time) > 10*time.Second {
		log.Print("ignored event")
		w.WriteHeader(422)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.last.Before(e.Time) {
		w.WriteHeader(204)
		return
	}
	resp, err := s.request(r, "GET", nil)
	if err != nil {
		w.WriteHeader(502)
		return
	}
	defer resp.Body.Close()
	var p pod
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&p) != nil {
		log.Print("pod read failed")
		w.WriteHeader(502)
		return
	}
	m := p.Metadata
	cs := p.Status.ContainerStatuses
	if m.Labels["demo"] != "allowed" || m.Labels["access"] != "online" || m.ResourceVersion == "" || len(cs) != 1 || cs[0].Name != "target" || !strings.HasPrefix(cs[0].ContainerID, "containerd://"+id) {
		log.Print("target mismatch")
		w.WriteHeader(409)
		return
	}
	if s.dry {
		log.Printf("dry-run target event=%s", e.Time)
		w.WriteHeader(202)
		return
	}
	patch, _ := json.Marshal([]map[string]string{
		{"op": "test", "path": "/metadata/resourceVersion", "value": m.ResourceVersion},
		{"op": "test", "path": "/metadata/labels/demo", "value": "allowed"},
		{"op": "test", "path": "/metadata/labels/access", "value": "online"},
		{"op": "replace", "path": "/metadata/labels/access", "value": "isolated"},
	})
	result, err := s.request(r, "PATCH", patch)
	if err != nil {
		w.WriteHeader(502)
		return
	}
	defer result.Body.Close()
	if result.StatusCode != 200 {
		log.Printf("patch rejected %d", result.StatusCode)
		w.WriteHeader(502)
		return
	}
	s.last = e.Time
	log.Printf("patch accepted incident-lab/target event=%s delay=%s", e.Time, time.Since(e.Time))
	w.WriteHeader(204)
}
func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds | log.LUTC)
	ca, err := os.ReadFile(sa + "ca.crt")
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(ca) {
		log.Fatal("CA unavailable")
	}
	key := os.Getenv("WEBHOOK_KEY")
	if len(key) < 32 {
		log.Fatal("missing webhook key")
	}
	h := &responder{api: "https://kubernetes.default.svc", auth: key, dry: os.Getenv("DRY_RUN") != "false", token: func() (string, error) { b, e := os.ReadFile(sa + "token"); return string(b), e }, client: &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}}}
	server := http.Server{Addr: ":8080", Handler: h, ReadTimeout: 4 * time.Second, WriteTimeout: 12 * time.Second, IdleTimeout: 30 * time.Second}
	log.Print(fmt.Sprintf("responder dry=%t", h.dry))
	log.Fatal(server.ListenAndServe())
}
