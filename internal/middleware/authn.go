// TASK A4, A5, A6 — authentication, authorization and accounting middleware. YOURS.
package middleware

import (
	"net/http"
	"strings"

	"onprem_release/internal/auth"
	"onprem_release/internal/httpx"
	"onprem_release/internal/model"
	"onprem_release/internal/store"
)

// TASK A4 — AuthN.
//
// Read "Authorization: Bearer <token>", validate it with auth.ValidateToken, make sure
// the user STILL EXISTS (s.GetUserByID), put a model.UserContext into the request
// context (model.ContextWithUser), then call next. On any problem answer 401 with a
// generic message. The role must come from the database, not from the token.
//
// Accounting hook: after the user is VERIFIED, fill the audit info of the request so the
// Audit middleware can log who it was:
//
//	if info := model.AuditInfoFromContext(ctx); info != nil { id := user.ID; info.UserID = &id; info.Username = user.Username }
//
// Never copy a username from an unverified token into the log.
func AuthN(s *store.Store) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Ambil header Authorization dan pastikan formatnya tepat: Bearer <token>.
			authParts := strings.Fields(r.Header.Get("Authorization"))
			if len(authParts) != 2 || !strings.EqualFold(authParts[0], "Bearer") {
				httpx.Error(w, http.StatusUnauthorized, "unauthorized")
				return
			}

			// Verifikasi signature, algoritma RS256, masa berlaku, dan klaim token.
			claims, err := auth.ValidateToken(authParts[1])
			if err != nil {
				httpx.Error(w, http.StatusUnauthorized, "unauthorized")
				return
			}

			// Pastikan store/database tersedia sebelum mencari user berdasarkan ID token.
			if s == nil || s.DB == nil {
				httpx.Error(w, http.StatusUnauthorized, "unauthorized")
				return
			}

			// Token valid belum cukup: pastikan user masih ada dan ambil role terbaru dari database.
			user, err := s.GetUserByID(r.Context(), claims.UserID)
			if err != nil || user == nil {
				httpx.Error(w, http.StatusUnauthorized, "unauthorized")
				return
			}

			// Catat identitas untuk Audit hanya setelah user berhasil diverifikasi di database.
			if info := model.AuditInfoFromContext(r.Context()); info != nil {
				id := user.ID
				info.UserID = &id
				info.Username = user.Username
			}

			// Simpan user tepercaya di context; role berasal dari database, bukan klaim token.
			ctx := model.ContextWithUser(r.Context(), model.UserContext{
				ID:       user.ID,
				Username: user.Username,
				Role:     user.Role,
			})

			// Identitas sudah diverifikasi, jadi teruskan request ke middleware berikutnya.
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
