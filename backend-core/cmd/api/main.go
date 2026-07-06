package main

import (
	"database/sql"
	"log"
	"net/http"
	"os"
	"sync/atomic"

	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
	"github.com/przem4l/remedylog/internal/database"
)

type apiConfig struct {
	FileserverHits atomic.Int32
	DB             *database.Queries
}

func main() {
	godotenv.Load("../.env")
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
	_ = cfg

	mux.HandleFunc("GET /api/healthz", handlerReadiness)
	mux.HandleFunc("POST /api/users", cfg.handlerUsersCreate)
	mux.HandleFunc("GET /api/users", cfg.middlewareAuth(cfg.handlerUsersGet))

	server := &http.Server{
		Addr:    ":" + port,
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
