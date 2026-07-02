package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync"

	"logmind/Doc/examples/distributed-order-system/common"
)

type reserveRequest struct {
	OrderID  string `json:"order_id"`
	SKU      string `json:"sku"`
	Quantity int    `json:"quantity"`
}

type reserveResponse struct {
	Status    string `json:"status"`
	SKU       string `json:"sku"`
	Reserved  int    `json:"reserved"`
	Remaining int    `json:"remaining"`
}

type inventory struct {
	mu         sync.Mutex
	stock      map[string]int
	logmindURL string
}

func main() {
	app := &inventory{
		stock: map[string]int{
			"widget-v1": 20,
			"gizmo-v2":  12,
		},
		logmindURL: getEnv("LOGMIND_URL", "http://localhost:8080"),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/reserve", app.handleReserve)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	port := getEnv("PORT", "18081")
	log.Printf("inventory listening on :%s", port)
	if err := http.ListenAndServe(":"+port, mux); err != nil {
		log.Fatal(err)
	}
}

func (i *inventory) handleReserve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req reserveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid reservation payload", http.StatusBadRequest)
		return
	}

	if req.OrderID == "" || req.SKU == "" || req.Quantity <= 0 {
		http.Error(w, "missing required reservation fields", http.StatusUnprocessableEntity)
		return
	}

	i.mu.Lock()
	defer i.mu.Unlock()

	remaining, ok := i.stock[req.SKU]
	if !ok {
		_ = common.Post(r.Context(), i.logmindURL, common.LogEntry{Service: "inventory", Level: "error", Message: fmt.Sprintf("unknown sku=%s order=%s", req.SKU, req.OrderID)})
		http.Error(w, "sku not found", http.StatusNotFound)
		return
	}
	if remaining < req.Quantity {
		_ = common.Post(r.Context(), i.logmindURL, common.LogEntry{Service: "inventory", Level: "error", Message: fmt.Sprintf("insufficient stock sku=%s order=%s requested=%d remaining=%d", req.SKU, req.OrderID, req.Quantity, remaining)})
		http.Error(w, "insufficient stock", http.StatusConflict)
		return
	}

	i.stock[req.SKU] = remaining - req.Quantity
	_ = common.Post(r.Context(), i.logmindURL, common.LogEntry{Service: "inventory", Level: "info", Message: fmt.Sprintf("reserved sku=%s order=%s qty=%d remaining=%d", req.SKU, req.OrderID, req.Quantity, i.stock[req.SKU])})

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(reserveResponse{
		Status:    "reserved",
		SKU:       req.SKU,
		Reserved:  req.Quantity,
		Remaining: i.stock[req.SKU],
	})
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
