package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"logmind/Doc/examples/distributed-order-system/common"
)

type checkoutRequest struct {
	OrderID  string  `json:"order_id"`
	SKU      string  `json:"sku"`
	Quantity int     `json:"quantity"`
	Amount   float64 `json:"amount"`
}

type checkoutResponse struct {
	OrderID    string `json:"order_id"`
	Status     string `json:"status"`
	Inventory  string `json:"inventory"`
	Payment    string `json:"payment"`
	TraceState string `json:"trace_state"`
}

type gateway struct {
	inventoryURL string
	paymentURL   string
	logmindURL   string
	client       *http.Client
}

func main() {
	g := &gateway{
		inventoryURL: getEnv("INVENTORY_URL", "http://localhost:18081"),
		paymentURL:   getEnv("PAYMENT_URL", "http://localhost:18082"),
		logmindURL:   getEnv("LOGMIND_URL", "http://localhost:8080"),
		client:       &http.Client{Timeout: 3 * time.Second},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/checkout", g.handleCheckout)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	port := getEnv("PORT", "18080")
	log.Printf("gateway listening on :%s", port)
	if err := http.ListenAndServe(":"+port, mux); err != nil {
		log.Fatal(err)
	}
}

func (g *gateway) handleCheckout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req checkoutRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid checkout payload", http.StatusBadRequest)
		return
	}

	if req.OrderID == "" || req.SKU == "" || req.Quantity <= 0 || req.Amount <= 0 {
		http.Error(w, "missing required checkout fields", http.StatusUnprocessableEntity)
		return
	}

	ctx := r.Context()
	_ = common.Post(ctx, g.logmindURL, common.LogEntry{Service: "gateway", Level: "info", Message: fmt.Sprintf("checkout received order=%s sku=%s qty=%d", req.OrderID, req.SKU, req.Quantity)})

	inventoryStatus, err := g.callDownstream(ctx, g.inventoryURL+"/reserve", map[string]any{
		"order_id": req.OrderID,
		"sku":      req.SKU,
		"quantity": req.Quantity,
	})
	if err != nil {
		_ = common.Post(ctx, g.logmindURL, common.LogEntry{Service: "gateway", Level: "error", Message: fmt.Sprintf("inventory reservation failed order=%s err=%v", req.OrderID, err)})
		http.Error(w, "inventory reservation failed: "+err.Error(), http.StatusBadGateway)
		return
	}

	paymentStatus, err := g.callDownstream(ctx, g.paymentURL+"/charge", map[string]any{
		"order_id": req.OrderID,
		"amount":   req.Amount,
	})
	if err != nil {
		_ = common.Post(ctx, g.logmindURL, common.LogEntry{Service: "gateway", Level: "error", Message: fmt.Sprintf("payment failed order=%s err=%v", req.OrderID, err)})
		http.Error(w, "payment failed: "+err.Error(), http.StatusBadGateway)
		return
	}

	_ = common.Post(ctx, g.logmindURL, common.LogEntry{Service: "gateway", Level: "info", Message: fmt.Sprintf("checkout completed order=%s", req.OrderID)})

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(checkoutResponse{
		OrderID:    req.OrderID,
		Status:     "completed",
		Inventory:  inventoryStatus,
		Payment:    paymentStatus,
		TraceState: "inventory->payment->gateway",
	})
}

func (g *gateway) callDownstream(ctx context.Context, targetURL string, payload map[string]any) (string, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := g.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(bodyBytes)))
	}
	return strings.TrimSpace(string(bodyBytes)), nil
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
