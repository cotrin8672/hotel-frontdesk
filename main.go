package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/alexedwards/scs/pgxstore"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed web/app/dist
var assets embed.FS

func handler(ping func(context.Context) error) *http.ServeMux {
	ui, err := fs.Sub(assets, "web/app/dist")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServerFS(ui))
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if ping(ctx) != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required")
	}
	db, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		log.Fatal("invalid database configuration")
	}
	defer db.Close()
	if len(os.Args) > 1 {
		if len(os.Args) != 4 || os.Args[1] != "admin" || os.Args[2] != "create" {
			log.Fatal("usage: hotel-frontdesk admin create LOGIN_ID")
		}
		createAdmin(db, os.Args[3])
		return
	}
	server := http.Server{
		Addr:              "127.0.0.1:8443",
		Handler:           routes(db, pgxstore.New(db)),
		ReadTimeout:       10 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       time.Minute,
	}
	log.Fatal(server.ListenAndServeTLS(os.Getenv("TLS_CERT"), os.Getenv("TLS_KEY")))
}
