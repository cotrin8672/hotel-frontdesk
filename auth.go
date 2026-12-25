package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
	"unicode/utf8"

	"github.com/alexedwards/argon2id"
	"github.com/alexedwards/scs/v2"
	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/term"
	"golang.org/x/time/rate"
)

func validPassword(pw string) bool {
	return utf8.ValidString(pw) && utf8.RuneCountInString(pw) >= 15 && len(pw) <= 1024
}

func createAdmin(pool *pgxpool.Pool, id string) {
	read := func(prompt string) string {
		fmt.Print(prompt)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if err != nil {
			log.Fatal("対話端末で実行してください")
		}
		return string(b)
	}
	pw := read("パスワード（15文字以上）: ")
	if !validPassword(pw) || pw != read("確認: ") {
		log.Fatal("パスワードの長さまたは確認入力が不正です")
	}
	hash, err := argon2id.CreateHash(pw, argon2id.DefaultParams)
	if err != nil || db.New(pool).CreateAdmin(context.Background(), db.CreateAdminParams{LoginID: id, PasswordHash: hash}) != nil {
		log.Fatal("作成できません。IDの形式・重複とDBの状態を確認してください")
	}
	fmt.Println("管理者を作成しました")
}

func routes(pool *pgxpool.Pool, store scs.Store) http.Handler {
	q := db.New(pool)
	s := scs.New()
	s.Store, s.HashTokenInStore = store, true
	s.Lifetime, s.IdleTimeout = 12*time.Hour, 15*time.Minute
	s.Cookie.Name, s.Cookie.Secure, s.Cookie.HttpOnly = "__Host-frontdesk", true, true
	s.Cookie.SameSite, s.Cookie.Persist = http.SameSiteStrictMode, false
	s.ErrorFunc = func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(503) }
	api := http.NewServeMux()
	// Independent rate limits, shared Argon2 memory budget.
	verify := make(chan struct{}, 2)
	authLimit := func(next http.HandlerFunc) http.HandlerFunc {
		attempts := rate.NewLimiter(rate.Every(3*time.Second), 5)
		return func(w http.ResponseWriter, r *http.Request) {
			if !attempts.Allow() {
				w.WriteHeader(429)
				return
			}
			select {
			case verify <- struct{}{}:
				defer func() { <-verify }()
			default:
				w.WriteHeader(429)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 8192)
			next(w, r)
		}
	}
	api.HandleFunc("POST /api/login", authLimit(loginHandler(q, s)))
	api.HandleFunc("POST /api/logout", func(w http.ResponseWriter, r *http.Request) {
		if s.Destroy(r.Context()) != nil {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	})
	protected := http.NewServeMux()
	draftRoutes(protected, pool, q)
	roomRoutes(protected, pool)
	lifecycleRoutes(protected, pool)
	guestRoutes(protected, pool)
	billingRoutes(protected, pool)
	staffRoutes(protected, pool, authLimit)
	todayRoutes(protected, q)
	historyRoutes(protected, q)
	settingsRoutes(protected, q)
	documentSettingsRoutes(protected, q)
	documentRoutes(protected, pool)
	api.Handle("/api/", requireStaff(q, s, protected))
	mux := handler(pool.Ping)
	sessions := s.LoadAndSave(api)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		sessions.ServeHTTP(w, r)
	})
	return http.NewCrossOriginProtection().Handler(mux)
}

func loginHandler(q *db.Queries, s *scs.SessionManager) http.HandlerFunc {
	dummy, err := argon2id.CreateHash("", argon2id.DefaultParams)
	if err != nil {
		panic(err)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if r.ParseForm() != nil || r.PostForm.Get("password") == "" {
			w.WriteHeader(400)
			return
		}
		ctx := r.Context()
		user, err := q.Credentials(ctx, r.PostForm.Get("login_id"))
		missing := errors.Is(err, pgx.ErrNoRows)
		if missing {
			user.PasswordHash = dummy
		} else if err != nil {
			w.WriteHeader(503)
			return
		}
		ok, err := argon2id.ComparePasswordAndHash(r.PostForm.Get("password"), user.PasswordHash)
		if err != nil || !ok || missing {
			w.WriteHeader(401)
			return
		}
		if s.RenewToken(ctx) != nil {
			w.WriteHeader(503)
			return
		}
		s.Put(ctx, "id", user.ID)
		s.Put(ctx, "version", user.AuthVersion)
		w.WriteHeader(204)
	}
}

type staffKey struct{}

func requireStaff(q *db.Queries, s *scs.SessionManager, protected http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		user, err := q.CurrentStaff(ctx, db.CurrentStaffParams{ID: s.GetInt64(ctx, "id"), AuthVersion: s.GetInt64(ctx, "version")})
		if errors.Is(err, pgx.ErrNoRows) {
			w.WriteHeader(401)
			return
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		if r.URL.Path == "/api/me" && r.Method == "GET" {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(user)
			return
		}
		if r.Header.Get("X-Staff-ID") != user.LoginID {
			w.WriteHeader(401)
			return
		}
		if user.Role != "admin" && user.Role != "staff" {
			w.WriteHeader(403)
			return
		}
		if user.MustChange && r.URL.Path != "/api/password" {
			w.WriteHeader(403)
			return
		}
		protected.ServeHTTP(w, r.WithContext(context.WithValue(ctx, staffKey{}, user)))
	}
}
