package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"time"
)

type HealthResponseObj struct {
	Message string `json:"message"`
	Version string `json:"version"`
}

type ShortenRequest struct {
	Url string `json:"url"`
}

type ShortenResponse struct {
	ShortCode string `json:"shortCode"`
	ShortURL  string `json:"shortUrl"`
}

type LinkStore interface {
	CreateLink(ctx context.Context, longURL string) (string, error)
	GetLink(ctx context.Context, shortCode string) (Link, error)
}

func (srv *Server) shortenUrlHandler(w http.ResponseWriter, r *http.Request) {
	req, err := DecodeJSONBody[ShortenRequest](w, r)
	if err != nil {
		writeError(w, err)
		return
	}

	if err := ValidateUrl(req); err != nil {
		writeError(w, err)
		return
	}

	shortCode, err := srv.db.CreateLink(r.Context(), req.Url)
	if err != nil {
		writeError(w, err)
		return
	}

	resp := ShortenResponse{ShortCode: shortCode, ShortURL: srv.baseURL + "/" + shortCode}
	writeJSON(w, http.StatusCreated, resp)
}

func (srv *Server) redirectHandler(w http.ResponseWriter, r *http.Request) {

	shortCode := r.PathValue("code")
	if err := ValidateShortCode(shortCode); err != nil {
		writeError(w, err)
		return
	}

	link, err := srv.db.GetLink(r.Context(), shortCode)
	if err != nil {
		writeError(w, err)
		return
	}

	click := Click{
		LinkID:    link.Id,
		ClickedAt: time.Now(),
		Referrer:  r.Referer(),
		UserAgent: r.UserAgent(),
		IPAddress: clientIP(r, srv.trustedIPHeader),
	}

	if err := srv.clicks.RecordClick(r.Context(), click); err != nil {
		slog.Warn("record click failed", "err", err, "linkID", link.Id)
	}

	http.Redirect(w, r, link.LongURL, http.StatusFound)
}

func (srv *Server) statsHandler(w http.ResponseWriter, r *http.Request) {
	shortCode := r.PathValue("code")
	if err := ValidateShortCode(shortCode); err != nil {
		writeError(w, err)
		return
	}

	// Code -> link id. Goes through the cache, same as a redirect.
	link, err := srv.db.GetLink(r.Context(), shortCode)
	if err != nil {
		writeError(w, err)
		return
	}

	stats, err := srv.stats.GetStats(r.Context(), link.Id)
	if err != nil {
		writeError(w, err)
		return
	}

	stats.ShortCode = shortCode
	writeJSON(w, http.StatusOK, stats)
}

func clientIP(r *http.Request, trustedHeader string) netip.Addr {
	if trustedHeader != "" {
		header := r.Header.Get(trustedHeader)
		addr, err := netip.ParseAddr(header)
		if err == nil {
			return addr.Unmap()
		}
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr // RemoteAddr had no port
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return addr.Unmap() // "::ffff:1.2.3.4" -> "1.2.3.4"
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	healthResponse := HealthResponseObj{Message: "server is up", Version: version}
	writeJSON(w, http.StatusOK, healthResponse)
}
