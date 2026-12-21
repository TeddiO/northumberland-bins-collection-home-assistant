package main

import (
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

var liveUPRN = flag.String("live-uprn", "", "run one live council lookup for the supplied address identifier")

// Serve council requests in memory. Even redirects cannot reach the network.
type mockCouncil struct {
	handler http.Handler
}

func (m mockCouncil) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	if req.URL.Scheme != "https" || req.URL.Host != "council.invalid" {
		return nil, fmt.Errorf("unexpected mock destination %q", req.URL.Host)
	}
	w := httptest.NewRecorder()
	m.handler.ServeHTTP(w, req.Clone(req.Context()))
	resp := w.Result()
	resp.Request = req
	return resp, nil
}

func mockClient(t *testing.T, handler http.Handler) *Client {
	t.Helper()
	client, err := newClient("https://council.invalid", false)
	if err != nil {
		t.Fatal(err)
	}
	client.httpClient.Transport = mockCouncil{handler}
	return client
}

func TestFetchCollections(t *testing.T) {
	const address = "Example House, Test Town"
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		status      string
		html        string
		collections []Collection
		message     string
	}{
		{
			status: statusOK,
			html: `<table>
 <tr><th>Date</th><th>Day</th><th>Type</th></tr>
 <tr><td>23 December</td><td>Wednesday</td><td>General Waste</td></tr>
 <tr><td>6 January</td><td>Wednesday</td><td>Recycling</td></tr>
 </table>`,
			collections: []Collection{
				{Date: "2026-12-23", Day: "Wednesday", Type: "general", Label: "General Waste"},
				{Date: "2027-01-06", Day: "Wednesday", Type: "recycling", Label: "Recycling"},
			},
		},
		{
			status:      statusNoCollections,
			html:        "<p>No upcoming bin collection days available for your address.</p>",
			collections: []Collection{},
			message:     "No upcoming bin collection days available for this address.",
		},
	} {
		t.Run(tc.status, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /address-select", func(w http.ResponseWriter, r *http.Request) {
				http.SetCookie(w, &http.Cookie{Name: "session", Value: "test-session"})
				fmt.Fprint(w, `<input type="hidden" name="_csrf" value="test-token">`)
			})
			mux.HandleFunc("POST /address-select", func(w http.ResponseWriter, r *http.Request) {
				cookie, err := r.Cookie("session")
				if err != nil || cookie.Value != "test-session" ||
					r.PostFormValue("_csrf") != "test-token" || r.PostFormValue("address") != "test-only" {
					http.Error(w, "invalid session or form", http.StatusBadRequest)
					return
				}
				fmt.Fprint(w, `<p class="ncc-body">`+address+"</p>"+tc.html)
			})
			client := mockClient(t, mux)
			client.now = func() time.Time { return now }
			got, err := client.fetchCollections(t.Context(), "test-only")
			if err != nil {
				t.Fatal(err)
			}
			if got.UPRN != "test-only" || got.Address != address || got.FetchedAt != now ||
				got.Status != tc.status || got.Message != tc.message || got.Available != (len(tc.collections) > 0) ||
				got.Collections == nil || !slices.Equal(got.Collections, tc.collections) {
				t.Fatalf("unexpected result: %+v", got)
			}
		})
	}
}

func TestFetchCollectionsLive(t *testing.T) {
	uprn := strings.TrimSpace(*liveUPRN)
	if uprn == "" {
		t.Skip("live council lookup requires -live-uprn")
	}
	if len(uprn) != 12 || strings.Trim(uprn, "0123456789") != "" {
		t.Fatal("expected a 12-digit council identifier")
	}
	client, err := newClient(defaultBaseURL, false)
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.fetchCollections(t.Context(), uprn)
	if err != nil {
		t.Fatalf("live council lookup failed (%s)", resultFromError("", time.Now(), err).Status)
	}
	t.Logf("status=%s collections=%d", result.Status, len(result.Collections))
}
