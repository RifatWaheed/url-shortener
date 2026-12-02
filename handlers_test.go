package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testBaseURL = "http://test.local"

type fakeStore struct {
	code string
	link Link
	err  error
}

func (f *fakeStore) CreateLink(ctx context.Context, longURL string) (string, error) {
	return f.code, f.err
}
func (f *fakeStore) GetLink(ctx context.Context, shortCode string) (Link, error) {
	return f.link, f.err
}

var _ LinkStore = (*fakeStore)(nil)

// fakeClickStore records every click it receives, so tests can assert on them.
// No mutex needed: in these tests the handler calls it synchronously.
type fakeClickStore struct {
	clicks []Click
}

func (f *fakeClickStore) RecordClick(ctx context.Context, c Click) error {
	f.clicks = append(f.clicks, c)
	return nil
}

var _ ClickStore = (*fakeClickStore)(nil)

// fakeStatsStore returns canned stats and remembers which link id it was asked for.
type fakeStatsStore struct {
	stats     Stats
	err       error
	gotLinkID int64
}

func (f *fakeStatsStore) GetStats(ctx context.Context, linkID int64) (Stats, error) {
	f.gotLinkID = linkID
	return f.stats, f.err
}

var _ StatsStore = (*fakeStatsStore)(nil)

type handlerCase struct {
	method        string
	path          string
	contentType   string
	body          string
	store         *fakeStore
	stats         *fakeStatsStore
	wantStatus    int
	wantCode      string // "" = don't check the JSON envelope
	wantShortURL  string // "" = don't check the shorten response
	wantLocation  string // "" = don't check the redirect target
	wantStatsCode string // "" = don't check the stats response
}

func TestHandlers(t *testing.T) {
	validBody := `{"url":"https://example.com"}`

	tests := map[string]handlerCase{
		// POST /shorten
		"POST /shorten wrong content type -> 415": {
			method:      http.MethodPost,
			path:        "/shorten",
			contentType: "application/xml",
			body:        validBody,
			wantStatus:  http.StatusUnsupportedMediaType,
			wantCode:    "content_type_invalid",
		},
		"POST /shorten body over 1MB -> 413": {
			method:      http.MethodPost,
			path:        "/shorten",
			contentType: "application/json",
			body:        `{"url":"https://example.com/` + strings.Repeat("a", 1<<20) + `"}`,
			wantStatus:  http.StatusRequestEntityTooLarge,
			wantCode:    "body_too_large",
		},
		"POST /shorten malformed JSON -> 400": {
			method:      http.MethodPost,
			path:        "/shorten",
			contentType: "application/json",
			body:        `{"url":`,
			wantStatus:  http.StatusBadRequest,
			wantCode:    "json_invalid",
		},
		"POST /shorten empty url -> 400": {
			method:      http.MethodPost,
			path:        "/shorten",
			contentType: "application/json",
			body:        `{"url":""}`,
			wantStatus:  http.StatusBadRequest,
			wantCode:    "url_required",
		},
		"POST /shorten ftp scheme -> 400": {
			method:      http.MethodPost,
			path:        "/shorten",
			contentType: "application/json",
			body:        `{"url":"ftp://example.com"}`,
			wantStatus:  http.StatusBadRequest,
			wantCode:    "url_scheme_invalid",
		},
		"POST /shorten success -> 201": {
			method:       http.MethodPost,
			path:         "/shorten",
			contentType:  "application/json",
			body:         validBody,
			store:        &fakeStore{code: "abc1234"},
			wantStatus:   http.StatusCreated,
			wantShortURL: testBaseURL + "/abc1234",
		},
		"POST /shorten code exhausted -> 503": {
			method:      http.MethodPost,
			path:        "/shorten",
			contentType: "application/json",
			body:        validBody,
			store:       &fakeStore{err: ErrCodeExhausted},
			wantStatus:  http.StatusServiceUnavailable,
			wantCode:    "short_code_exhausted",
		},
		"POST /shorten store failure -> 500": {
			method:      http.MethodPost,
			path:        "/shorten",
			contentType: "application/json",
			body:        validBody,
			store:       &fakeStore{err: errors.New("connection refused")},
			wantStatus:  http.StatusInternalServerError,
			wantCode:    "internal_server_error",
		},

		// GET /{code}
		"GET malformed code -> 404": {
			method:     http.MethodGet,
			path:       "/abc-123",
			wantStatus: http.StatusNotFound,
			wantCode:   "link_not_found",
		},
		"GET unknown code -> 404": {
			method:     http.MethodGet,
			path:       "/abc1234",
			store:      &fakeStore{err: ErrLinkNotFound},
			wantStatus: http.StatusNotFound,
			wantCode:   "link_not_found",
		},
		"GET expired code -> 410": {
			method:     http.MethodGet,
			path:       "/abc1234",
			store:      &fakeStore{err: ErrLinkExpired},
			wantStatus: http.StatusGone,
			wantCode:   "link_expired",
		},
		"GET valid code -> 302": {
			method:       http.MethodGet,
			path:         "/abc1234",
			store:        &fakeStore{link: Link{LongURL: "https://example.com/page"}},
			wantStatus:   http.StatusFound,
			wantLocation: "https://example.com/page",
		},

		// GET /stats/{code}
		"GET /stats malformed code -> 404": {
			method:     http.MethodGet,
			path:       "/stats/abc-123",
			wantStatus: http.StatusNotFound,
			wantCode:   "link_not_found",
		},
		"GET /stats unknown code -> 404": {
			method:     http.MethodGet,
			path:       "/stats/abc1234",
			store:      &fakeStore{err: ErrLinkNotFound},
			wantStatus: http.StatusNotFound,
			wantCode:   "link_not_found",
		},
		"GET /stats store failure -> 500": {
			method:     http.MethodGet,
			path:       "/stats/abc1234",
			store:      &fakeStore{link: Link{Id: 42}},
			stats:      &fakeStatsStore{err: errors.New("connection refused")},
			wantStatus: http.StatusInternalServerError,
			wantCode:   "internal_server_error",
		},
		"GET /stats success -> 200": {
			method:        http.MethodGet,
			path:          "/stats/abc1234",
			store:         &fakeStore{link: Link{Id: 42}},
			stats:         &fakeStatsStore{stats: Stats{TotalClicks: 5}},
			wantStatus:    http.StatusOK,
			wantStatsCode: "abc1234",
		},

		// method routing
		"DELETE /shorten -> 405": {
			method:     http.MethodDelete,
			path:       "/shorten",
			wantStatus: http.StatusMethodNotAllowed,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if tc.store == nil {
				tc.store = &fakeStore{}
			}
			if tc.stats == nil {
				tc.stats = &fakeStatsStore{}
			}
			clicks := &fakeClickStore{}
			srv := &Server{db: tc.store, clicks: clicks, stats: tc.stats, baseURL: testBaseURL}

			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}

			rec := httptest.NewRecorder()
			srv.routes().ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body: %s", rec.Code, tc.wantStatus, rec.Body.String())
			}

			if tc.wantCode != "" {
				assertErrorCode(t, rec, tc.wantCode)
			}

			if tc.wantShortURL != "" {
				var resp ShortenResponse
				if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
					t.Fatalf("decode shorten response: %v", err)
				}
				if resp.ShortURL != tc.wantShortURL {
					t.Errorf("shortUrl = %q, want %q", resp.ShortURL, tc.wantShortURL)
				}
			}

			if tc.wantLocation != "" {
				if got := rec.Header().Get("Location"); got != tc.wantLocation {
					t.Errorf("Location = %q, want %q", got, tc.wantLocation)
				}
				// A successful redirect must record exactly one click.
				if len(clicks.clicks) != 1 {
					t.Errorf("recorded %d clicks, want 1", len(clicks.clicks))
				}
			}

			if tc.wantStatsCode != "" {
				var resp Stats
				if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
					t.Fatalf("decode stats response: %v", err)
				}
				if resp.ShortCode != tc.wantStatsCode {
					t.Errorf("shortCode = %q, want %q", resp.ShortCode, tc.wantStatsCode)
				}
				// The handler must look up stats by the link's id, not something else.
				if tc.stats.gotLinkID != tc.store.link.Id {
					t.Errorf("GetStats got link id %d, want %d", tc.stats.gotLinkID, tc.store.link.Id)
				}
			}
		})
	}
}

// assertErrorCode decodes the JSON error envelope and checks its code field.
func assertErrorCode(t *testing.T, rec *httptest.ResponseRecorder, wantCode string) {
	t.Helper()

	var resp errorResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode error envelope: %v; body: %s", err, rec.Body.String())
	}
	if resp.Error.Code != wantCode {
		t.Errorf("error code = %q, want %q", resp.Error.Code, wantCode)
	}
}
