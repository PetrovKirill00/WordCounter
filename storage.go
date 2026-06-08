package main

import "sync"

type MemoryStorage struct {
	mu     sync.Mutex
	counts map[string]int64
}

func NewMemoryStorage() *MemoryStorage {
	return &MemoryStorage{
		mu:     sync.Mutex{},
		counts: make(map[string]int64),
	}
}

func (ms *MemoryStorage) Add(counts map[string]int64) {
	ms.mu.Lock()
	defer ms.mu.Unlock()

	for word, count := range counts {
		ms.counts[word] += count
	}
}

func (ms *MemoryStorage) List() []wordCount {
	ms.mu.Lock()
	defer ms.mu.Unlock()

	result := make([]wordCount, 0, len(ms.counts))
	for word, count := range ms.counts {
		result = append(result, wordCount{
			Word:  word,
			Count: count,
		})
	}
	return standardSortWordCounts(result)
}
