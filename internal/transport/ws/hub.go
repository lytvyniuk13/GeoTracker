package ws

import (
	"encoding/json"
	"log"
	"sync"

	"github.com/gorilla/websocket"
)

type Client struct {
	UserID int
	Conn   *websocket.Conn
	Send   chan []byte
}

type Hub struct {
	mu      sync.RWMutex
	clients map[int]map[*Client]bool // userID -> множина активних вкладок браузера
}

func NewHub() *Hub {
	return &Hub{
		clients: make(map[int]map[*Client]bool),
	}
}

func (h *Hub) Register(c *Client) {
	h.mu.Lock()
	if h.clients[c.UserID] == nil {
		h.clients[c.UserID] = make(map[*Client]bool)
	}
	h.clients[c.UserID][c] = true
	h.mu.Unlock()

	go c.writePump()
	go h.readPump(c)
}

func (h *Hub) Unregister(c *Client) {
	h.mu.Lock()
	if userClients, ok := h.clients[c.UserID]; ok {
		if _, exists := userClients[c]; exists {
			delete(userClients, c)
			close(c.Send)
		}
		if len(userClients) == 0 {
			delete(h.clients, c.UserID)
		}
	}
	h.mu.Unlock()
	_ = c.Conn.Close()
}

// BroadcastToUser надсилає JSON-оновлення всім активним сесіям конкретного користувача
func (h *Hub) BroadcastToUser(userID int, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		log.Printf("ws marshal error: %v", err)
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients[userID] {
		select {
		case client.Send <- data:
		default:
			// Якщо буфер клієнта переповнений (повільний інтернет), пропускаємо кадр, щоб не блокувати API
		}
	}
}

func (c *Client) writePump() {
	for msg := range c.Send {
		if err := c.Conn.WriteMessage(websocket.TextMessage, msg); err != nil {
			break
		}
	}
}

func (h *Hub) readPump(c *Client) {
	defer h.Unregister(c)
	for {
		// Читаємо вхідні фрейми лише для відстеження розриву з'єднання (Ping/Pong/Close)
		if _, _, err := c.Conn.ReadMessage(); err != nil {
			break
		}
	}
}