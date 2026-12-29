package middleware

import (
	"net/http"

	"onprem_release/internal/httpx"
	"onprem_release/internal/model"
)

// TASK A5 — authorization (roles).
//
// RequireRole lets a request through only if the user in the context
// (model.UserFromContext) has one of the allowed roles. Deny by default:
// no user in the context -> 401, wrong role -> 403.
// Test it with: go test ./internal/middleware -v
//
// Penjelasan tambahan: middleware ini membaca user dari context, menolak user
// tanpa autentikasi dengan 401, dan menolak role yang tidak diizinkan dengan 403.
func RequireRole(roles ...string) func(http.Handler) http.Handler {
	// Buat set role sekali saat middleware disiapkan, bukan berulang pada setiap request.
	allowed := make(map[string]struct{}, len(roles))
	for _, role := range roles {
		// Simpan role sebagai anggota set tanpa menyimpan data tambahan.
		allowed[role] = struct{}{}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// AuthN seharusnya sudah memasukkan user terverifikasi ke context request.
			user, ok := model.UserFromContext(r.Context())
			if !ok {
				// Tidak ada user di context berarti request belum terautentikasi.
				httpx.Error(w, http.StatusUnauthorized, "unauthorized")
				return
			}

			// User sudah terautentikasi, tetapi role yang tidak ada di set tidak berhak mengakses.
			if _, ok := allowed[user.Role]; !ok {
				httpx.Error(w, http.StatusForbidden, "forbidden")
				return
			}

			// Role diizinkan, jadi teruskan request ke middleware atau handler berikutnya.
			next.ServeHTTP(w, r)
		})
	}
}
