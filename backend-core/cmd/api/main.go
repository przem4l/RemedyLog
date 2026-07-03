package main

import (
	"log"
	"os"
	"net/http"
	"sync/atomic"

	"github.com/joho/godotenv"
)

type ApiConfig struct {
	FileserverHits atomic.Int32
}

func main() {
	godotenv.Load("../.env")
	port := os.Getenv("PORT")
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/healthz", handlerReadiness)

	server := &http.Server{
		Addr: ":" + port,
		Handler: mux,
	}

	log.Println("Starting server on :8080")
	log.Fatal(server.ListenAndServe())
}

func handlerReadiness(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))	
}