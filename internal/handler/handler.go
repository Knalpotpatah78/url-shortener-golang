package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"
	"url-shortener/internal/shortener"
	"url-shortener/internal/store"
	"url-shortener/internal/web"
)

type Handler struct {
	store   *store.Store
	baseURL string
}

func New(s *store.Store, baseURL string) *Handler {
	return &Handler{
		store:   s,
		baseURL: strings.TrimRight(baseURL, "/"),
	}
}

type shortenRequest struct {
	URL       string `json:"url"`
	ExpiresIn *int64 `json:"expires_in"`
	ExpiresAt string `json:"expires_at"`
}

type linkResponse struct {
	ShortURL     string  `json:"short_url"`
	RedirectURL  string  `json:"redirect_url"`
	Code         string  `json:"code"`
	OriginalURL  string  `json:"original_url"`
	Clicks       int64   `json:"clicks"`
	ExpiresAt    *string `json:"expires_at,omitempty"`
	Expired      bool    `json:"expired"`
	QRCodeURL    string  `json:"qr_code_url"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func (h *Handler) Shorten(w http.ResponseWriter, r *http.Request) {
	var req shortenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	originalURL, err := normalizeURL(req.URL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	expiresAt, err := parseExpiration(req.ExpiresIn, req.ExpiresAt)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if existing, ok := h.store.GetActiveByURL(originalURL); ok {
		writeJSON(w, http.StatusOK, h.toLinkResponse(existing))
		return
	}

	code, err := h.generateUniqueCode()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate short code")
		return
	}

	link := &store.Link{
		Code:        code,
		OriginalURL: originalURL,
		Clicks:      0,
		ExpiresAt:   expiresAt,
		CreatedAt:   time.Now(),
	}
	h.store.Save(link)

	writeJSON(w, http.StatusCreated, h.toLinkResponse(link))
}

func (h *Handler) Redirect(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimPrefix(r.URL.Path, "/")
	if code == "" || strings.Contains(code, "/") {
		http.NotFound(w, r)
		return
	}

	link, err := h.store.Get(code)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if link.IsExpired() {
		writeError(w, http.StatusGone, "link has expired")
		return
	}

	if err := h.store.IncrementClicks(code); err != nil {
		if errors.Is(err, store.ErrExpired) {
			writeError(w, http.StatusGone, "link has expired")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	http.Redirect(w, r, link.OriginalURL, http.StatusFound)
}

func (h *Handler) GetLink(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimPrefix(r.URL.Path, "/api/links/")
	if code == "" || strings.Contains(code, "/") {
		writeError(w, http.StatusBadRequest, "invalid code")
		return
	}

	link, err := h.store.Get(code)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "link not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, h.toLinkResponse(link))
}

func (h *Handler) QRCode(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimPrefix(r.URL.Path, "/api/qr/")
	if code == "" || strings.Contains(code, "/") {
		writeError(w, http.StatusBadRequest, "invalid code")
		return
	}

	link, err := h.store.Get(code)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "link not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if link.IsExpired() {
		writeError(w, http.StatusGone, "link has expired")
		return
	}

	shortURL := h.baseURL + "/" + link.Code
	png, err := qrcode.Encode(shortURL, qrcode.Medium, 256)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate QR code")
		return
	}

	w.Header().Set("Content-Type", "image/png")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(png)
}

func (h *Handler) Home(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(web.IndexHTML)
}

func (h *Handler) Health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) toLinkResponse(link *store.Link) linkResponse {
	shortURL := h.baseURL + "/" + link.Code
	var expiresAt *string
	if link.ExpiresAt != nil {
		formatted := link.ExpiresAt.UTC().Format(time.RFC3339)
		expiresAt = &formatted
	}
	return linkResponse{
		ShortURL:    shortURL,
		RedirectURL: shortURL,
		Code:        link.Code,
		OriginalURL: link.OriginalURL,
		Clicks:      link.Clicks,
		ExpiresAt:   expiresAt,
		Expired:     link.IsExpired(),
		QRCodeURL:   h.baseURL + "/api/qr/" + link.Code,
	}
}

func (h *Handler) generateUniqueCode() (string, error) {
	for i := 0; i < 5; i++ {
		code, err := shortener.Generate()
		if err != nil {
			return "", err
		}
		if _, err := h.store.Get(code); errors.Is(err, store.ErrNotFound) {
			return code, nil
		}
	}
	return "", errors.New("could not generate unique code")
}

func parseExpiration(expiresIn *int64, expiresAt string) (*time.Time, error) {
	if expiresIn != nil && expiresAt != "" {
		return nil, errors.New("use either expires_in or expires_at, not both")
	}
	if expiresIn != nil {
		if *expiresIn <= 0 {
			return nil, errors.New("expires_in must be greater than 0")
		}
		t := time.Now().Add(time.Duration(*expiresIn) * time.Second)
		return &t, nil
	}
	if expiresAt != "" {
		t, err := time.Parse(time.RFC3339, expiresAt)
		if err != nil {
			return nil, errors.New("expires_at must be a valid RFC3339 timestamp")
		}
		if !t.After(time.Now()) {
			return nil, errors.New("expires_at must be in the future")
		}
		return &t, nil
	}
	return nil, nil
}

func normalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("url is required")
	}

	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("invalid url")
	}

	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", errors.New("url must use http or https")
	}

	if parsed.Host == "" {
		return "", errors.New("invalid url")
	}

	return parsed.String(), nil
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}
