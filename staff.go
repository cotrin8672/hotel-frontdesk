package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"

	"github.com/alexedwards/argon2id"
	"github.com/cotrin8672/hotel-frontdesk/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var loginPattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`)

func staffRoutes(mux *http.ServeMux, pool *pgxpool.Pool, limit func(http.HandlerFunc) http.HandlerFunc) {
	q := db.New(pool)
	mux.HandleFunc("GET /api/staff", func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(staffKey{}).(db.CurrentStaffRow).Role != "admin" {
			w.WriteHeader(403)
			return
		}
		rows, err := q.ListStaff(r.Context())
		if err != nil {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(rows)
	})
	change := limit(func(w http.ResponseWriter, r *http.Request) { staffChange(pool, w, r) })
	mux.HandleFunc("POST /api/password", change)
	mux.HandleFunc("POST /api/staff/{action}", change)
}

func staffChange(pool *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor := ctx.Value(staffKey{}).(db.CurrentStaffRow)
	action := r.PathValue("action")
	if r.URL.Path == "/api/password" {
		action = "password"
	} else if actor.Role != "admin" || action == "password" {
		w.WriteHeader(403)
		return
	}
	if r.ParseForm() != nil {
		w.WriteHeader(400)
		return
	}
	f := r.PostForm
	login, role := f.Get("login_id"), f.Get("role")
	if action != "password" && (login == actor.LoginID || !loginPattern.MatchString(login)) {
		w.WriteHeader(422)
		return
	}
	var password, temporary, hash string
	switch action {
	case "password":
		password = f.Get("new_password")
		if status := checkPasswordChange(ctx, db.New(pool), actor.LoginID, f.Get("current_password"), password); status != 0 {
			w.WriteHeader(status)
			return
		}
	case "create", "reset":
		if action == "create" && role != "staff" && role != "admin" {
			w.WriteHeader(422)
			return
		}
		temporary = rand.Text()
		password = temporary
	case "enable", "disable":
	default:
		w.WriteHeader(404)
		return
	}
	if password != "" {
		var err error
		hash, err = argon2id.CreateHash(password, argon2id.DefaultParams)
		if err != nil {
			w.WriteHeader(503)
			return
		}
	}
	change := accountChange{action: action, login: login, role: role, hash: hash}
	err := change.apply(ctx, pool, actor)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		w.WriteHeader(409)
	case err != nil:
		w.WriteHeader(503)
	case temporary != "":
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"temporary": temporary})
	default:
		w.WriteHeader(204)
	}
}

func checkPasswordChange(ctx context.Context, q *db.Queries, login, current, password string) int {
	if !validPassword(password) || password == current {
		return 422
	}
	cred, err := q.Credentials(ctx, login)
	if err != nil {
		return 503
	}
	if ok, err := argon2id.ComparePasswordAndHash(current, cred.PasswordHash); err != nil || !ok {
		return 422
	}
	return 0
}

type accountChange struct{ action, login, role, hash string }

func (c accountChange) apply(ctx context.Context, pool *pgxpool.Pool, actor db.CurrentStaffRow) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Serialize account changes so two admins cannot disable each other.
		if _, err := tx.Exec(ctx, "LOCK TABLE staff IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		queries := db.New(tx)
		_, err := queries.CurrentStaff(ctx, db.CurrentStaffParams{ID: actor.ID, AuthVersion: actor.AuthVersion})
		if err != nil {
			return err
		}
		var id int64
		switch c.action {
		case "create":
			id, err = queries.AddStaff(ctx, db.AddStaffParams{LoginID: c.login, Role: c.role, PasswordHash: c.hash})
		case "reset":
			id, err = queries.ResetPassword(ctx, db.ResetPasswordParams{LoginID: c.login, PasswordHash: c.hash})
		case "password":
			id, err = queries.ChangePassword(ctx, db.ChangePasswordParams{ID: actor.ID, PasswordHash: c.hash, AuthVersion: actor.AuthVersion})
		case "enable", "disable":
			id, err = queries.SetActive(ctx, db.SetActiveParams{LoginID: c.login, Active: c.action == "enable"})
		default:
			return errors.New("invalid staff action")
		}
		if err != nil {
			return err
		}
		return queries.StaffEvent(ctx, db.StaffEventParams{ActorID: actor.ID, SubjectID: id, Action: c.action})
	})
}
