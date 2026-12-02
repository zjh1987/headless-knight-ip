package server

import "sync"

// Hub 维护 SSE 订阅者集合，向所有订阅者非阻塞广播消息。
type Hub struct {
	mu          sync.Mutex
	subscribers map[chan string]struct{}
}

// NewHub 创建 Hub。
func NewHub() *Hub {
	return &Hub{subscribers: make(map[chan string]struct{})}
}

// Subscribe 注册一个新订阅者。
func (h *Hub) Subscribe() chan string {
	ch := make(chan string, 4)
	h.mu.Lock()
	h.subscribers[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

// Unsubscribe 移除订阅者并关闭其通道。
func (h *Hub) Unsubscribe(ch chan string) {
	h.mu.Lock()
	delete(h.subscribers, ch)
	h.mu.Unlock()
	close(ch)
}

// Publish 向所有订阅者投递消息，通道满则丢弃。
func (h *Hub) Publish(msg string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subscribers {
		select {
		case ch <- msg:
		default:
		}
	}
}
