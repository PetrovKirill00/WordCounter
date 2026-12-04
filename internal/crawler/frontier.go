package crawler

import (
	"net/url"
	"time"
)

// Frontier хранит FIFO-очереди по origin. В каждый момент origin
// встречается в origins ровно один раз, если его очередь не пуста.
// Frontier предназначен для последовательного обхода одним crawler.
type Frontier struct {
	queues           map[string][]string
	origins          []string
	pending          map[string]struct{}
	size             int
	maxSize          int
	maxURLsPerOrigin int
}

func newFrontier(maxSize, maxURLsPerOrigin int) *Frontier {
	return &Frontier{
		queues:           make(map[string][]string),
		pending:          make(map[string]struct{}),
		maxSize:          maxSize,
		maxURLsPerOrigin: maxURLsPerOrigin,
	}
}

func (f *Frontier) Len() int {
	return f.size
}

// Push принимает предварительно нормализованный абсолютный HTTP(S) URL.
// При переполнении сохраняем уже принятые URL, отклоняя новый.
func (f *Frontier) Push(rawURL string) bool {
	if f.size >= f.maxSize {
		return false
	}
	if _, exists := f.pending[rawURL]; exists {
		return false
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	origin := urlOrigin(u)
	queue := f.queues[origin]
	if len(queue) >= f.maxURLsPerOrigin {
		return false
	}
	if len(queue) == 0 {
		f.origins = append(f.origins, origin)
	}
	f.queues[origin] = append(queue, rawURL)
	f.pending[rawURL] = struct{}{}
	f.size++
	return true
}

// Pop извлекает старейший URL первого origin и перемещает
// этот origin в конец очереди, если у него ещё есть страницы.
func (f *Frontier) Pop() (string, bool) {
	if f.size == 0 {
		return "", false
	}
	origin := f.origins[0]
	f.origins[0] = "" // Не удерживаем удалённые строки в памяти.
	f.origins = f.origins[1:]
	queue := f.queues[origin]
	rawURL := queue[0]
	queue[0] = ""
	queue = queue[1:]
	if len(queue) == 0 {
		delete(f.queues, origin)
	} else {
		f.queues[origin] = queue
		f.origins = append(f.origins, origin)
	}
	delete(f.pending, rawURL)
	f.size--
	return rawURL, true
}

// PopReady проверяет не более одного полного круга origin.
// Заблокированные очереди удаляются, временно недоступные сохраняются.
// Если готовых URL нет, wait — время до ближайшего доступного origin
// (0 означает, что frontier опустел). availability не выполняет I/O.
func (f *Frontier) PopReady(
	availability func(origin string) (wait time.Duration, blocked bool),
) (rawURL string, ok bool, wait time.Duration) {
	for remaining := len(f.origins); remaining > 0; remaining-- {
		origin := f.origins[0]
		delay, blocked := availability(origin)
		switch {
		case blocked:
			for _, rawURL := range f.queues[origin] {
				delete(f.pending, rawURL)
				f.size--
			}
			delete(f.queues, origin)
			f.origins[0] = ""
			f.origins = f.origins[1:]
		case delay <= 0:
			rawURL, ok = f.Pop()
			return rawURL, ok, 0
		default:
			if wait == 0 || delay < wait {
				wait = delay
			}
			// Оставляем URL в очереди; переносим только origin.
			f.origins[0] = ""
			f.origins = append(f.origins[1:], origin)
		}
	}
	return "", false, wait
}
