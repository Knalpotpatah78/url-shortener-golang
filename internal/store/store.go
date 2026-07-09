package store

import (
	"errors"
	"sync"
	"time"
)

var (
	ErrNotFound = errors.New("short URL not found")
	ErrExpired  = errors.New("short URL has expired")
)

type Link struct {
	Code        string
	OriginalURL string
	Clicks      int64
	ExpiresAt   *time.Time
	CreatedAt   time.Time
}

func (l *Link) IsExpired() bool {
	if l.ExpiresAt == nil {
		return false
	}
	return time.Now().After(*l.ExpiresAt)
}

type Store struct {
	mu    sync.RWMutex
	links map[string]*Link
	byURL map[string]string
}

func New() *Store {
	return &Store{
		links: make(map[string]*Link),
		byURL: make(map[string]string),
	}
}

func (s *Store) Save(link *Link) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.links[link.Code] = link
	if !link.IsExpired() {
		s.byURL[link.OriginalURL] = link.Code
	}
}

func (s *Store) Get(code string) (*Link, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	link, ok := s.links[code]
	if !ok {
		return nil, ErrNotFound
	}
	return link, nil
}

func (s *Store) GetActiveByURL(originalURL string) (*Link, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	code, ok := s.byURL[originalURL]
	if !ok {
		return nil, false
	}
	link, ok := s.links[code]
	if !ok || link.IsExpired() {
		return nil, false
	}
	return link, true
}

func (s *Store) IncrementClicks(code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	link, ok := s.links[code]
	if !ok {
		return ErrNotFound
	}
	if link.IsExpired() {
		delete(s.byURL, link.OriginalURL)
		return ErrExpired
	}
	link.Clicks++
	return nil
}
