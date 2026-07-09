package main

import (
	"fmt"
	"log"
	"net/http"
	"os"

	"url-shortener/internal/handler"
	"url-shortener/internal/store"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8084"
	}

	baseURL := os.Getenv("BASE_URL")
	if baseURL == "" {
		baseURL = fmt.Sprintf("http://localhost:%s", port)
	}

	s := store.New()
	h := handler.New(s, baseURL)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", h.Home)
	mux.HandleFunc("POST /api/shorten", h.Shorten)
	mux.HandleFunc("GET /api/health", h.Health)
	mux.HandleFunc("GET /api/links/{code}", h.GetLink)
	mux.HandleFunc("GET /api/qr/{code}", h.QRCode)
	mux.HandleFunc("GET /{code}", h.Redirect)

	addr := ":" + port
	log.Printf("URL shortener running on %s", baseURL)
	log.Fatal(http.ListenAndServe(addr, mux))
}
