package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

// pinsFile is .txt so readSessions, which reads every *.json in dir, skips it.
const pinsFile = "pinned_sessions.txt"

var pinsMu sync.Mutex

// pinsHandler keeps the pinned session ids on disk, so every browser and
// Chrome profile sees the same pins. GET returns null until the first PUT.
func pinsHandler(dir string) http.HandlerFunc {
	path := filepath.Join(dir, pinsFile)
	return func(w http.ResponseWriter, r *http.Request) {
		pinsMu.Lock()
		defer pinsMu.Unlock()
		switch r.Method {
		case http.MethodGet:
			var ids []string
			if b, err := os.ReadFile(path); err == nil {
				if json.Unmarshal(b, &ids) != nil || ids == nil {
					ids = []string{}
				}
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			json.NewEncoder(w).Encode(ids)
		case http.MethodPut:
			var ids []string
			b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			if err != nil || json.Unmarshal(b, &ids) != nil || ids == nil {
				http.Error(w, "需要 JSON 字串陣列", http.StatusBadRequest)
				return
			}
			out, _ := json.Marshal(ids)
			// Written in place: renaming over a file Windows Defender is scanning fails with Access is denied.
			if err := os.WriteFile(path, out, 0o644); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.Header().Set("Allow", "GET, PUT")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}
}
