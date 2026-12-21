package main

import (
	"context"
	"encoding/json"
	"html/template"
	"log"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	cooldown     = 5 * time.Minute
	pollInterval = 6 * time.Hour
)

type lookupService struct {
	client  *Client
	uprn    string
	changed chan struct{}

	mu     sync.Mutex
	latest Result
}

func (s *lookupService) snapshot() Result {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.latest
}

// Serialize the GET/POST pair because both requests share a session cookie.
// Cache failures too so repeated requests can't bypass the cooldown.
func (s *lookupService) lookup(reason string, interval time.Duration) (Result, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	start := s.client.now()
	if !s.latest.FetchedAt.IsZero() && start.Sub(s.latest.FetchedAt) < interval {
		if reason == "manual" {
			log.Print("manual lookup skipped during cooldown")
			s.requestSync()
		}

		return s.latest, false
	}

	log.Printf("fetching NCC collections (%s)", reason)

	result, err := s.client.fetchCollections(context.Background(), s.uprn)
	if err != nil {
		result = resultFromError(s.uprn, s.client.now(), err)
	}

	log.Printf("NCC lookup finished: status=%s collections=%d duration=%s", result.Status, len(result.Collections), s.client.now().Sub(start).Round(time.Millisecond))

	s.latest = result
	s.requestSync()

	return result, true
}

func (s *lookupService) requestSync() {
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

func (s *lookupService) run(ha *homeAssistant) {
	s.lookup("startup", pollInterval)

	var retry <-chan time.Time
	var attempts int

	for {
		next := s.snapshot().FetchedAt.Add(pollInterval)

		select {
		case <-time.After(time.Until(next)):
			s.lookup("scheduled", pollInterval)
			continue
		case <-s.changed:
			attempts = 0
		case <-retry:
		}

		retry = nil
		if err := ha.syncSensors(s.snapshot()); err != nil {
			log.Printf("Home Assistant sync failed: %v", err)

			if attempts < 3 {
				retry = time.After(time.Minute << attempts)
				attempts++
			}
		}
	}
}

func ingressOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil || host != "172.30.32.2" {
			http.Error(w, "Supervisor ingress required", http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}

var page = template.Must(template.New("bins").Parse(`<!doctype html>
<html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Northumberland Bins</title>
<style>body{color-scheme:light dark;background:Canvas;color:CanvasText;font:1rem/1.6 system-ui;max-width:36rem;margin:3rem auto;padding:0 1rem}button{font:inherit;border:none;border-radius:.6rem;padding:.55rem 1rem;background:#006a83;color:white;cursor:pointer}li{padding:.4rem 0}</style>
<h1>Northumberland Bins</h1>
{{if .Message}}<p role="status">{{.Message}}</p>{{end}}
{{with .Result}}{{if .Status}}<p>Last lookup · {{.FetchedAt.Format "02 Jan 2006 15:04:05 UTC"}} · {{.Status}}</p>
{{if .Message}}<p>{{.Message}}</p>{{end}}
<ul>{{range .Collections}}<li><strong>{{.Label}}</strong> · {{.Day}}, {{.Date}}</li>{{end}}</ul>
{{else}}<p>Waiting for the first lookup.</p>{{end}}{{end}}
<form method="post"><button>Refresh collections</button></form>
<p>Allow five minutes between lookups.</p></html>`))

func (s *lookupService) routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	mux.HandleFunc("GET /collections", func(w http.ResponseWriter, r *http.Request) {
		result, _ := s.lookup("REST", cooldown)

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(result); err != nil {
			log.Printf("encode response: %v", err)
		}
	})

	render := func(w http.ResponseWriter, r *http.Request) {
		var result Result
		var message string

		if r.Method == http.MethodPost {
			var updated bool
			result, updated = s.lookup("manual", cooldown)
			if !updated {
				message = "Lookup skipped. Try again after " + result.FetchedAt.Add(cooldown).Format("15:04:05 UTC") + "."
			}
		} else {
			result = s.snapshot()
		}

		w.Header().Set("Cache-Control", "no-store")
		if err := page.Execute(w, struct {
			Result  Result
			Message string
		}{result, message}); err != nil {
			log.Printf("render page: %v", err)
		}
	}

	mux.HandleFunc("GET /{$}", render)
	mux.HandleFunc("POST /{$}", render)

	return mux
}
