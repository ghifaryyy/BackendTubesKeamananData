package handler

import (
	"errors"
	"net/http"
	"sync"
	"time"

	"onprem_release/internal/auth"
	"onprem_release/internal/httpx"
	"onprem_release/internal/model"
	"onprem_release/internal/store"
)

const (
	maxFailedLogins = 5                // Jumlah kegagalan yang memicu lockout.
	lockoutDuration = 15 * time.Minute // Lama akun dikunci setelah mencapai batas kegagalan.
)

var (
	loginStateMu sync.Mutex                   // Kunci akses supaya dua request bersamaan tidak mengacaukan hitungan.
	failedLogins = make(map[string]int)       // Menyimpan jumlah login gagal untuk setiap username.
	lockedUntil  = make(map[string]time.Time) // Menyimpan waktu berakhirnya lockout untuk setiap username.
)

const dummyPasswordHash = "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy"

// Hash dummy untuk menjalankan pengecekan bcrypt saat username tidak ditemukan.
// Tujuannya membuat waktu respons lebih mirip dengan kasus password yang salah.

// TASK A1 — login.
//
// POST /api/v1/login   {"username": "...", "password": "..."}
//
//  1. Read the body (httpx.DecodeJSON); a missing field -> 400.
//  2. Tell the audit middleware which username was attempted:
//     if info := model.AuditInfoFromContext(r.Context()); info != nil { info.Username = ... }
//  3. LOCKOUT: after 5 failed attempts in a row for a username, answer 429 for the next
//     15 minutes for that username, even with the correct password. A successful
//     login resets the counter. Check the lockout BEFORE checking the password.
//     A package-level variable is enough, for example:
//     var (mu sync.Mutex; fails = map[string]int{}; lockedUntil = map[string]time.Time{})
//     (the mutex is needed because every request runs in its own goroutine).
//     Count failures for unknown usernames too, otherwise 429 tells which names exist.
//  4. Find the user (h.Store.GetUserByUsername; store.ErrNotFound means unknown user).
//     An unknown user and a wrong password must give the SAME answer: 401
//     {"error": "invalid credentials"}, and should take about the same time
//     (hint: still run auth.CheckPassword against a dummy hash when the user does not exist).
//  5. On success: auth.GenerateToken(user, h.Cfg.JWTTTL), set info.UserID, answer 200 {"token": "..."}.
//
// Server errors: httpx.ServerError. Never put a password or a token in a log.
// Check: make run, then make check-api (the login, lockout and audit lines).
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) { // Menangani request POST /api/v1/login.
	var request struct {
		Username string `json:"username"` // Menampung nilai "username" dari JSON request.
		Password string `json:"password"` // Menampung nilai "password" dari JSON request.
	}
	if err := httpx.DecodeJSON(w, r, &request); err != nil { // Membaca dan memvalidasi body JSON. Kalau formatnya salah, masuk ke blok ini.
		if info := model.AuditInfoFromContext(r.Context()); info != nil { // Mengambil informasi audit yang disiapkan middleware, kalau tersedia.
			info.Username = request.Username // Mencatat username yang sempat terbaca untuk audit.
		}
		httpx.Error(w, http.StatusBadRequest, "invalid request") // Mengirim status 400 karena body request tidak valid.
		return
	}
	if info := model.AuditInfoFromContext(r.Context()); info != nil { // Mengambil informasi audit setelah JSON berhasil dibaca.
		info.Username = request.Username // Menyimpan username yang dicoba, termasuk jika nanti login gagal.
	}
	if request.Username == "" || request.Password == "" { // Memeriksa apakah salah satu field wajib masih kosong.
		httpx.Error(w, http.StatusBadRequest, "username and password are required") // Mengirim 400 jika username atau password tidak diberikan.
		return
	}

	now := time.Now()                         // Mengambil waktu sekarang untuk pemeriksaan dan pencatatan lockout.
	if isLoginLocked(request.Username, now) { // Memeriksa lockout sebelum mencari user atau mengecek password.
		httpx.Error(w, http.StatusTooManyRequests, "account temporarily locked") // Mengirim 429 jika username masih dikunci, meskipun password benar.
		return
	}

	user, err := h.Store.GetUserByUsername(r.Context(), request.Username) // Mencari akun berdasarkan username menggunakan query S1.
	if errors.Is(err, store.ErrNotFound) {                                // Masuk ke sini jika query menyatakan username tidak ditemukan.
		auth.CheckPassword(request.Password, dummyPasswordHash)        // Tetap menjalankan bcrypt supaya kerja password kira-kira sama lamanya.
		recordFailedLogin(request.Username, now)                       // Menambah hitungan gagal untuk username ini.
		httpx.Error(w, http.StatusUnauthorized, "invalid credentials") // Memberi jawaban yang sama seperti password salah: status 401 dan pesan umum.
		return
	}
	if err != nil { // Menangani error database selain "user tidak ditemukan".
		httpx.ServerError(w, err) // Mencatat sebab error di server dan mengirim 500 ke pemanggil.
		return
	}
	if !auth.CheckPassword(request.Password, user.PasswordHash) {
		// Mengecek password yang dikirim dengan hash tersimpan.
		// Tanda ! berarti masuk ke blok jika password TIDAK cocok.

		recordFailedLogin(request.Username, now)                       // Menambah jumlah kegagalan untuk username itu.
		httpx.Error(w, http.StatusUnauthorized, "invalid credentials") // Mengirim 401 dengan pesan yang sama seperti username yang tidak ditemukan.
		return
	}

	if info := model.AuditInfoFromContext(r.Context()); info != nil {
		// Ambil informasi audit dari request.
		// Lanjutkan hanya kalau informasi audit tersedia.

		id := user.ID                 // Salin ID user yang sudah ditemukan dan password-nya sudah benar.
		info.UserID = &id             // Masukkan alamat ID tersebut ke informasi audit.
		info.Username = user.Username // Catat username dari data user terverifikasi, bukan dari input mentah.
	}

	clearLoginFailures(request.Username)                 // Password benar: hapus hitungan gagal dan status lockout sebelumnya.
	token, err := auth.GenerateToken(user, h.Cfg.JWTTTL) // Membuat JWT untuk user, dengan lama berlaku dari konfigurasi.
	if err != nil {                                      // Memeriksa apakah pembuatan token mengalami kegagalan.
		httpx.ServerError(w, err) // Mengirim 500 dan mencatat penyebabnya di server.
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"token": token}) // Login berhasil: mengirim status 200 dan token dalam JSON.
}

func isLoginLocked(username string, now time.Time) bool { // Mengecek apakah username sedang berada dalam masa lockout.
	loginStateMu.Lock()         // Mengunci akses ke map selama pemeriksaan.
	defer loginStateMu.Unlock() // Membuka kunci saat fungsi selesai, termasuk jika fungsi keluar lebih awal.

	until, ok := lockedUntil[username] // Mengambil waktu berakhir lockout dan mengecek apakah username ada di map.
	if !ok {                           // Tidak ada catatan lockout untuk username itu.
		return false // Berarti username tidak sedang dikunci.

	}
	if now.Before(until) { // Memeriksa apakah waktu sekarang masih sebelum waktu berakhir lockout.
		return true // Masa lockout masih berlaku.

	}
	delete(lockedUntil, username)  // Lockout sudah berakhir; hapus status kuncinya.
	delete(failedLogins, username) // Hapus juga hitungan gagal lama setelah masa lockout berakhir.
	return false
}

func recordFailedLogin(username string, now time.Time) { // Mencatat satu kegagalan login untuk username.
	loginStateMu.Lock()         // Mengunci map agar aman saat ada request bersamaan.
	defer loginStateMu.Unlock() // Membuka kunci saat fungsi selesai.

	failedLogins[username]++                       // Menambah hitungan gagal username sebanyak satu.
	if failedLogins[username] >= maxFailedLogins { // Memeriksa apakah jumlah gagal sudah mencapai batas lima.
		lockedUntil[username] = now.Add(lockoutDuration) // Menetapkan waktu buka kunci menjadi 15 menit dari sekarang.
	}
}

func clearLoginFailures(username string) { // Membersihkan data kegagalan setelah login berhasil.
	loginStateMu.Lock()         // Mengunci map agar perubahan aman dari request bersamaan.
	defer loginStateMu.Unlock() // Membuka kunci saat fungsi selesai.

	delete(failedLogins, username) // Menghapus jumlah kegagalan username.
	delete(lockedUntil, username)  // Menghapus status lockout username.

}
