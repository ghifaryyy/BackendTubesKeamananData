package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"onprem_release/internal/auth"
	"onprem_release/internal/config"
	"onprem_release/internal/db"
	"onprem_release/internal/model"
	"onprem_release/internal/store"
)

func okHandler(called *bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*called = true
		w.WriteHeader(http.StatusOK)
	})
}

func TestRequireRole(t *testing.T) {
	tests := []struct {
		name string
		user *model.UserContext
		want int
	}{
		{"no user in the context", nil, http.StatusUnauthorized},
		{"analyst on an admin route", &model.UserContext{ID: 2, Username: "analyst", Role: "analyst"}, http.StatusForbidden},
		{"admin on an admin route", &model.UserContext{ID: 1, Username: "admin", Role: "admin"}, http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			h := RequireRole("admin")(okHandler(&called))
			req := httptest.NewRequest(http.MethodGet, "/x", nil)
			if tt.user != nil {
				req = req.WithContext(model.ContextWithUser(req.Context(), *tt.user))
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
			if called != (tt.want == http.StatusOK) {
				t.Errorf("next handler called = %v, want %v", called, tt.want == http.StatusOK)
			}
		})
	}
}

// These requests must be refused before any database lookup, so no store is needed.
func TestAuthNRejectsMissingOrMalformedTokens(t *testing.T) {
	for _, header := range []string{"", "Bearer", "Bearer ", "Bearer abc.def", "Basic dXNlcjpwYXNz", "Token abc"} {
		called := false
		h := AuthN(nil)(okHandler(&called))
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("Authorization %q: status = %d, want 401", header, rec.Code)
		}
		if called {
			t.Errorf("Authorization %q: the next handler must not run", header)
		}
	}
}

func TestAuthNAcceptsValidTokenAndUsesDatabaseRole(t *testing.T) {
	// Konfigurasi dan database diperlukan untuk menguji jalur token valid end-to-end.
	cfg, err := config.Load()
	if err != nil {
		t.Skipf("database settings are missing: run with `make test`: %v", err)
	}

	// Tes berjalan dari folder package, jadi ubah path relatif key agar menunjuk ke root proyek.
	privateKeyPath, publicKeyPath := cfg.JWTPrivateKeyPath, cfg.JWTPublicKeyPath
	if !filepath.IsAbs(privateKeyPath) {
		privateKeyPath = filepath.Join("..", "..", privateKeyPath)
	}
	if !filepath.IsAbs(publicKeyPath) {
		publicKeyPath = filepath.Join("..", "..", publicKeyPath)
	}
	if err := auth.LoadKeys(privateKeyPath, publicKeyPath); err != nil {
		t.Fatalf("load JWT keys (run `make setup` first): %v", err)
	}

	// Buka database yang sama dengan server dan pastikan akun analyst hasil seed tersedia.
	pool, err := db.NewPool(context.Background(), cfg.DatabaseURL)
	if err != nil {
		t.Skipf("database is not reachable: run `make up` and `make seed` first: %v", err)
	}
	defer pool.Close()
	s := store.New(pool)

	analyst, err := s.GetUserByUsername(context.Background(), "analyst")
	if errors.Is(err, store.ErrNotFound) {
		t.Skip("seeded analyst is missing: run `make seed` first")
	}
	if err != nil {
		t.Fatalf("get seeded analyst (S1 must be implemented): %v", err)
	}

	// Buat token valid yang mengklaim admin untuk user analyst.
	// Middleware harus mengabaikan role di token dan memakai role database.
	tokenUser := *analyst
	tokenUser.Role = "admin"
	token, err := auth.GenerateToken(&tokenUser, time.Minute)
	if err != nil {
		t.Fatalf("generate test token: %v", err)
	}

	auditInfo := &model.AuditInfo{}
	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req = req.WithContext(model.ContextWithAuditInfo(req.Context(), auditInfo))

	rec := httptest.NewRecorder()
	handler := AuthN(s)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Pastikan AuthN memasukkan role hasil database ke context handler.
		user, ok := model.UserFromContext(r.Context())
		if !ok {
			t.Error("verified user is missing from request context")
		} else if user.ID != analyst.ID || user.Username != analyst.Username || user.Role != analyst.Role {
			t.Errorf("context user = %+v, want database user %+v", user, analyst)
		}

		// Pastikan Audit menerima identitas database yang sudah diverifikasi.
		if auditInfo.UserID == nil || *auditInfo.UserID != analyst.ID || auditInfo.Username != analyst.Username {
			t.Errorf("audit identity = %+v, want verified database user", auditInfo)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}
