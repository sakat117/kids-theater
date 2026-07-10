// Package httputil provides shared HTTP response helpers for JSON APIs and
// error handling, reducing boilerplate across handler code.
package httputil

import (
	"encoding/json"
	"log"
	"net/http"
)

// JSON writes the given payload as a JSON response with the given status code.
// Sets Content-Type to application/json.
func JSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("httputil.JSON encode error: %v", err)
	}
}

// Error writes err.Error() as a JSON error response with the given status code.
// The response body is {"error": "..."}.
func Error(w http.ResponseWriter, status int, err error) {
	payload := map[string]string{"error": err.Error()}
	JSON(w, status, payload)
}
