package main

import (
	"database/sql"
	"log"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
	"github.com/przem4l/remedylog/internal/database"
)

type apiConfig struct {
	FileserverHits atomic.Int32
	DB             *database.Queries
}

func main() {
	if err := godotenv.Load("../.env"); err != nil {
		log.Println("Warning: .env file not found, relying on environment variables")
	}
	port := os.Getenv("PORT")
	mux := http.NewServeMux()

	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		log.Fatal("DB_URL environment variable is not set")
	}
	db, err := sql.Open("postgres", dbURL)
	if err != nil {
		log.Fatal("Cannot connect to database: ", err)
	}
	defer db.Close()

	dbQueries := database.New(db)

	cfg := apiConfig{
		FileserverHits: atomic.Int32{},
		DB:             dbQueries,
	}

	mux.HandleFunc("GET /api/healthz", handlerReadiness)
	mux.HandleFunc("POST /api/users", cfg.handlerUsersCreate)
	mux.HandleFunc("GET /api/users", cfg.middlewareAuth(cfg.handlerUsersGet))
	mux.HandleFunc("POST /api/tickets", cfg.middlewareAuth(cfg.handlerTicketsCreate))
	mux.HandleFunc("GET /api/tickets", cfg.middlewareAuth(cfg.handlerTicketsGet))

	server := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Println("Starting server on :8080")
	log.Fatal(server.ListenAndServe())
}

func handlerReadiness(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("OK"))
}
