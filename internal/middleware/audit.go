package middleware

import (
	"context"
	"log"
	"net/http"

	"onprem_release/internal/httpx"
	"onprem_release/internal/model"
	"onprem_release/internal/store"
)

// TASK A6 — accounting.
//
// Audit is the OUTERMOST middleware of a route, so it also records denied requests
// (401, 403) and login attempts (including 429).
//  1. create `info := &model.AuditInfo{}` and put it into the request context
//     (model.ContextWithAuditInfo) BEFORE calling next; AuthN and Login fill it in
//  2. wrap the ResponseWriter with httpx.NewStatusRecorder to learn the status code
//  3. after next has run, write one row with s.InsertAuditLog: user id and username
//     from info (empty when unknown), method, path, query, status code,
//     httpx.ClientIP(r) and the user agent. If writing fails, log it and carry on.
// Use context.WithoutCancel(r.Context()) so a client that disconnects does not lose the entry.
// audit_logs.username is VARCHAR(50): cut a longer attempted username to 50 characters,
// otherwise the INSERT fails and an attacker's login attempt disappears from the log.
// Never store a password or a token.
func Audit(s *store.Store) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Siapkan wadah identitas agar Login atau AuthN bisa mengisinya selama request diproses.
			info := &model.AuditInfo{}

			// Taruh wadah itu di context sebelum memanggil handler berikutnya.
			ctx := model.ContextWithAuditInfo(r.Context(), info)
			r = r.WithContext(ctx)

			// Bungkus response agar status akhir (misalnya 401 atau 403) bisa dicatat.
			recorder := httpx.NewStatusRecorder(w)

			// Jalankan middleware dan handler berikutnya; mereka dapat mengisi info identitas.
			next.ServeHTTP(recorder, r)

			// Ambil username untuk audit dan batasi sesuai kapasitas kolom VARCHAR(50).
			username := info.Username
			usernameRunes := []rune(username)
			if len(usernameRunes) > 50 {
				username = string(usernameRunes[:50])
			}

			// Bentuk satu catatan dari request dan status; body, password, dan token tidak disalin.
			entry := model.AuditLog{
				UserID:     info.UserID,
				Username:   username,
				Method:     r.Method,
				Path:       r.URL.Path,
				Query:      r.URL.RawQuery,
				StatusCode: recorder.Status,
				IPAddress:  httpx.ClientIP(r),
				UserAgent:  r.UserAgent(),
			}

			// Simpan log meskipun context request dibatalkan karena client terputus.
			auditCtx := context.WithoutCancel(r.Context())
			if err := s.InsertAuditLog(auditCtx, entry); err != nil {
				// Laporkan kegagalan penyimpanan di server tanpa membocorkan detail ke client.
				log.Printf("audit: failed to insert request log: %v", err)
			}
		})
	}
}
