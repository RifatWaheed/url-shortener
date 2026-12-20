package main

import (
	"net/http"
)

type Server struct {
	db              LinkStore
	clicks          ClickStore
	stats           StatsStore
	baseURL         string
	limiter         *RateLimiter // nil = no rate limiting (e.g. in tests)
	trustedIPHeader string
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	shorten := s.shortenUrlHandler
	if s.limiter != nil {
		shorten = s.limiter.limit(shorten)
	}

	mux.HandleFunc("POST /shorten", shorten)
	mux.HandleFunc("GET /{code}", s.redirectHandler)
	mux.HandleFunc("GET /stats/{code}", s.statsHandler)
	mux.HandleFunc("GET /health", healthHandler)

	return logRequests(recoverPanic(mux))
}
