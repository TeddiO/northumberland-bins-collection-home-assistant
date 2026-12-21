package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLookupCooldown(t *testing.T) {
	var gets atomic.Int32
	ncc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			if gets.Add(1) == 1 {
				w.WriteHeader(503)
				return
			}
			fmt.Fprint(w, `<input name="_csrf" value="token">`)
			return
		}
		fmt.Fprint(w, "No upcoming bin collection days available for your address")
	}))
	defer ncc.Close()
	client, err := newClient(ncc.URL, false)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	client.now = func() time.Time { return now }
	s := &lookupService{client: client, uprn: "123"}
	handler := ingressOnly(s.routes())
	call := func(method, path, addr string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = addr + ":4567"
		handler.ServeHTTP(w, r)
		return w
	}
	const supervisor = "172.30.32.2"
	if call("POST", "/", "192.0.2.1").Code != 403 || call("GET", "/", supervisor).Code != 200 || gets.Load() != 0 {
		t.Fatal("unexpected ingress access or fetch")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { call("POST", "/", supervisor) })
	}
	wg.Wait()
	if gets.Load() != 1 || s.snapshot().Status != statusError {
		t.Fatal("concurrent requests were not coalesced")
	}
	s.changed = make(chan struct{}, 1)
	now = now.Add(cooldown - time.Second)
	if !strings.Contains(call("POST", "/", supervisor).Body.String(), "Lookup skipped") {
		t.Fatal("missing cooldown feedback")
	}
	if len(s.changed) != 1 {
		t.Fatal("manual refresh during cooldown should request a cached sensor sync")
	}
	call("GET", "/collections", supervisor)
	if gets.Load() != 1 {
		t.Fatal("REST bypassed cooldown")
	}
	now = now.Add(time.Second)
	call("POST", "/", supervisor)
	if gets.Load() != 2 || s.snapshot().Status != statusNoCollections {
		t.Fatal("refresh failed after cooldown")
	}
	now = now.Add(pollInterval)
	if _, updated := s.lookup("scheduled", pollInterval); !updated || gets.Load() != 3 {
		t.Fatal("scheduled lookup missed")
	}
}

func TestSupervisorAndSensorRecovery(t *testing.T) {
	states := map[string]sensorState{}
	writes := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/addons/self/info" {
			fmt.Fprint(w, `{"result":"ok","data":{"options":{"uprn":"0123"},"ingress_port":62042}}`)
			return
		}
		id, ok := strings.CutPrefix(r.URL.Path, "/core/api/states/sensor.northumberland_next_")
		if !ok {
			w.WriteHeader(400)
			return
		}
		if r.Method == "POST" {
			var state sensorState
			if err := json.NewDecoder(r.Body).Decode(&state); err != nil {
				t.Error(err)
			}
			states[id] = state
			writes++
			w.WriteHeader(201)
		} else if state, ok := states[id]; ok {
			json.NewEncoder(w).Encode(state)
		} else {
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	ha := &homeAssistant{client: server.Client(), token: "secret", baseURL: server.URL}
	info, err := ha.info()
	if err != nil || info.Options.UPRN != "0123" || info.IngressPort != 62042 {
		t.Fatalf("info: %+v %v", info, err)
	}
	result := Result{FetchedAt: time.Now().UTC(), Status: statusOK, Available: true, Collections: []Collection{
		{Type: "general", Date: "2027-01-02"}, {Type: "recycling", Date: "2027-01-09"},
	}}
	for range 2 {
		if err := ha.syncSensors(result); err != nil {
			t.Fatal(err)
		}
	}
	if writes != 4 || states["bin_collection"].State != "2027-01-02" || states["general_waste_collection"].State != "2027-01-02" || states["recycling_collection"].State != "2027-01-09" || states["garden_waste_collection"].State != "unknown" {
		t.Fatalf("unexpected states: %+v (%d writes)", states, writes)
	}
	clear(states)
	if err := ha.syncSensors(result); err != nil || writes != 8 {
		t.Fatalf("recovery failed: %v", err)
	}
	states["bin_collection"] = sensorState{State: "other"}
	if ha.syncSensors(result) == nil || writes != 8 {
		t.Fatal("expected entity conflict")
	}
}
