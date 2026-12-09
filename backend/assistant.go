package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type assistantChatRequest struct {
	Message string `json:"message"`
}

type geminiPart struct {
	Text string `json:"text,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiRequest struct {
	SystemInstruction geminiContent   `json:"systemInstruction,omitempty"`
	Contents          []geminiContent `json:"contents"`
}

func assistantStatus(w http.ResponseWriter, r *http.Request) {
	keySet := strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) != ""
	model := strings.TrimSpace(os.Getenv("GEMINI_MODEL"))
	if model == "" {
		model = "gemini-2.5-flash"
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"enabled": keySet,
		"model":   model,
		"voice":   true,
	})
}

func shopContext(storeID int64) (string, error) {
	var products, lowStock, salesToday, expensesToday int
	var salesKobo, expensesKobo int64

	if err := db.QueryRow(`SELECT COUNT(*) FROM products WHERE store_id = ?`, storeID).Scan(&products); err != nil {
		return "", err
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM products WHERE store_id = ? AND stock <= low_stock_level`, storeID).Scan(&lowStock); err != nil {
		return "", err
	}
	if err := db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(total), 0) FROM sales WHERE store_id = ? AND date(created_at) = date('now')`, storeID).Scan(&salesToday, &salesKobo); err != nil {
		return "", err
	}
	if err := db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(amount), 0) FROM expenses WHERE store_id = ? AND date(created_at) = date('now')`, storeID).Scan(&expensesToday, &expensesKobo); err != nil {
		return "", err
	}

	var lowStockNames strings.Builder
	rows, err := db.Query(`SELECT name, stock, low_stock_level FROM products WHERE store_id = ? AND stock <= low_stock_level ORDER BY stock ASC LIMIT 10`, storeID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var name string
			var stock, level int
			if rows.Scan(&name, &stock, &level) == nil {
				fmt.Fprintf(&lowStockNames, "- %s: %d in stock (alert level %d)\n", name, stock, level)
			}
		}
	}

	return fmt.Sprintf("Store snapshot:\nProducts: %d\nLow-stock products: %d\nToday's sales: %d, total %d kobo\nToday's expenses: %d, total %d kobo\nLow-stock details:\n%s",
		products, lowStock, salesToday, salesKobo, expensesToday, expensesKobo, lowStockNames.String()), nil
}

func assistantChat(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	if key == "" {
		http.Error(w, "AI assistant is not configured", http.StatusServiceUnavailable)
		return
	}

	var req assistantChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	req.Message = strings.TrimSpace(req.Message)
	if req.Message == "" {
		http.Error(w, "message is required", http.StatusBadRequest)
		return
	}
	if len(req.Message) > 4000 {
		http.Error(w, "message is too long", http.StatusRequestEntityTooLarge)
		return
	}

	u := currentUser(r)
	contextText, err := shopContext(u.StoreID)
	if err != nil {
		http.Error(w, "could not read shop data", http.StatusInternalServerError)
		return
	}

	model := strings.TrimSpace(os.Getenv("GEMINI_MODEL"))
	if model == "" {
		model = "gemini-2.5-flash"
	}
	url := "https://generativelanguage.googleapis.com/v1beta/models/" + model + ":generateContent?key=" + key

	payload := geminiRequest{
		SystemInstruction: geminiContent{Parts: []geminiPart{{Text: "You are the ShopManager AI copilot for " + u.StoreName + ". Answer concisely and practically for Nigerian small businesses. Use only the provided store snapshot. Never invent inventory, sales, expenses, or customers. Amounts in the snapshot are kobo; convert to naira before presenting them. Never claim to execute a database change: the assistant is currently read-only. If a request requires an action, state exactly what action the user should take in the app."}}},
		Contents:          []geminiContent{{Role: "user", Parts: []geminiPart{{Text: contextText + "\n\nUser request: " + req.Message}}}},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		http.Error(w, "could not prepare AI request", http.StatusInternalServerError)
		return
	}
	client := &http.Client{Timeout: 30 * time.Second}
	providerReq, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		http.Error(w, "could not prepare AI request", http.StatusInternalServerError)
		return
	}
	providerReq.Header.Set("Content-Type", "application/json")
	providerResp, err := client.Do(providerReq)
	if err != nil {
		http.Error(w, "AI provider timed out", http.StatusBadGateway)
		return
	}
	defer providerResp.Body.Close()

	if providerResp.StatusCode < 200 || providerResp.StatusCode >= 300 {
		io.Copy(io.Discard, providerResp.Body)
		http.Error(w, "AI provider rejected the request", http.StatusBadGateway)
		return
	}

	var result struct {
		Candidates []struct {
			Content struct {
				Parts []geminiPart `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.NewDecoder(providerResp.Body).Decode(&result); err != nil {
		http.Error(w, "AI provider returned an invalid response", http.StatusBadGateway)
		return
	}

	var answer strings.Builder
	if len(result.Candidates) > 0 {
		for _, part := range result.Candidates[0].Content.Parts {
			answer.WriteString(part.Text)
		}
	}
	if answer.Len() == 0 {
		http.Error(w, "AI provider returned no answer", http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"answer": strings.TrimSpace(answer.String())})
}

func registerAssistantRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /assistant/status", assistantStatus)
	mux.HandleFunc("POST /assistant/chat", assistantChat)
}
