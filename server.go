package main

import (
	"net/http"
)

type Server struct {
	db      LinkStore
	clicks  ClickStore
	baseURL string
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /shorten", s.shortenUrlHandler)
	mux.HandleFunc("GET /{code}", s.redirectHandler)
	mux.HandleFunc("GET /health", healthHandler)

	return logRequests(recoverPanic(mux))
}
