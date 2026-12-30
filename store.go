package main

import (
	"log"
	"sync"
	"time"

	"stikku/internal/config"
)

// store writes the settings a moment after the last change, as a slider
// being dragged changes them many times a second.
type store struct {
	path  string
	mu    sync.Mutex
	next  *config.Config
	timer *time.Timer
}

func (s *store) save(c config.Config) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c = c.Clone()
	s.next = &c
	if s.timer == nil {
		s.timer = time.AfterFunc(500*time.Millisecond, s.flush)
	} else {
		s.timer.Reset(500 * time.Millisecond)
	}
}

// flush writes what is waiting.
func (s *store) flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.next == nil {
		return
	}
	if err := s.next.Save(s.path); err != nil {
		log.Println("pengaturan tidak tersimpan:", err)
		return
	}
	s.next = nil
}
