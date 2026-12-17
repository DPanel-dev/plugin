package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"
)

func main() {
	config := map[string]string{
		"DISPLAY_TITLE":   os.Getenv("DISPLAY_TITLE"),
		"DISPLAY_MESSAGE": os.Getenv("DISPLAY_MESSAGE"),
		"DISPLAY_COUNT":   os.Getenv("DISPLAY_COUNT"),
		"DISPLAY_MODE":    os.Getenv("DISPLAY_MODE"),
		"DISPLAY_TAGS":    os.Getenv("DISPLAY_TAGS"),
		"DISPLAY_COLOR":   os.Getenv("DISPLAY_COLOR"),
		"START_AT":        os.Getenv("START_AT"),
		"DISPLAY_NOTE":    os.Getenv("DISPLAY_NOTE"),
	}

	mux := http.NewServeMux()
	static := http.FileServer(http.Dir("asset"))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		static.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /api/test", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if err := json.NewEncoder(w).Encode(config); err != nil {
			log.Printf("write test response: %v", err)
		}
	})
	server := &http.Server{
		Addr:              "127.0.0.1:80",
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Fatal(server.ListenAndServe())
}
