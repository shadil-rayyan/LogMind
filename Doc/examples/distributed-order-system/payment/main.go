package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"os"
	"time"

	"logmind/Doc/examples/distributed-order-system/common"
)

type chargeRequest struct {
	OrderID string  `json:"order_id"`
	Amount  float64 `json:"amount"`
}

type chargeResponse struct {
	Status        string `json:"status"`
	Authorization string `json:"authorization_id"`
}

func main() {
	rand.New(rand.NewSource(time.Now().UnixNano()))

	logmindURL := getEnv("LOGMIND_URL", "http://localhost:8080")
	mux := http.NewServeMux()
	mux.HandleFunc("/charge", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var req chargeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid payment payload", http.StatusBadRequest)
			return
		}

		if req.OrderID == "" || req.Amount <= 0 {
			http.Error(w, "missing required payment fields", http.StatusUnprocessableEntity)
			return
		}

		if req.Amount > 5000 {
			_ = common.Post(r.Context(), logmindURL, common.LogEntry{Service: "payment", Level: "error", Message: fmt.Sprintf("payment declined order=%s amount=%.2f", req.OrderID, req.Amount)})
			http.Error(w, "payment declined", http.StatusPaymentRequired)
			return
		}

		authorization := fmt.Sprintf("auth_%06d", rand.Intn(1000000))
		_ = common.Post(r.Context(), logmindURL, common.LogEntry{Service: "payment", Level: "info", Message: fmt.Sprintf("payment authorized order=%s amount=%.2f auth=%s", req.OrderID, req.Amount, authorization)})

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(chargeResponse{Status: "authorized", Authorization: authorization})
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	port := getEnv("PORT", "18082")
	log.Printf("payment listening on :%s", port)
	if err := http.ListenAndServe(":"+port, mux); err != nil {
		log.Fatal(err)
	}
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
