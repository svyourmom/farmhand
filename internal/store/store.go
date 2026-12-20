// Package store provides the bounded, ephemeral profile cache.
package store

import (
	"sort"
	"sync"
	"time"

	"github.com/svyourmom/farmhand/internal/model"
)

const maxNodes = 100

// Store is a concurrency-safe in-memory cache. It is intentionally not a
// replacement for FastFarm's authoritative inventory.
type Store struct {
	mu    sync.RWMutex
	nodes map[string]model.Profile
}

// New creates an empty profile cache.
func New() *Store {
	return &Store{nodes: make(map[string]model.Profile)}
}

// Put inserts or replaces a profile. If the cache is full, the oldest profile
// is evicted to keep memory bounded.
func (s *Store) Put(profile model.Profile) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.nodes[profile.NodeID]; !exists && len(s.nodes) >= maxNodes {
		oldestID := ""
		var oldest time.Time
		for id, candidate := range s.nodes {
			if oldestID == "" || candidate.CollectedAt.Before(oldest) {
				oldestID, oldest = id, candidate.CollectedAt
			}
		}
		delete(s.nodes, oldestID)
	}
	s.nodes[profile.NodeID] = profile
}

// List returns profiles sorted by node ID for stable dashboard rendering.
func (s *Store) List() []model.Profile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	profiles := make([]model.Profile, 0, len(s.nodes))
	for _, profile := range s.nodes {
		profiles = append(profiles, profile)
	}
	sort.Slice(profiles, func(i, j int) bool { return profiles[i].NodeID < profiles[j].NodeID })
	return profiles
}

// MarkOffline marks a cached node unavailable without discarding its last
// known inventory.
func (s *Store) MarkOffline(nodeID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	profile, ok := s.nodes[nodeID]
	if !ok {
		return
	}
	profile.Reachable = false
	profile.Health = model.HealthUnknown
	profile.Detail = "Node reported offline by FastFarm"
	s.nodes[nodeID] = profile
}
