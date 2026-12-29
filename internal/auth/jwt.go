// Claims and LoadKeys are PROVIDED. GenerateToken and ValidateToken are YOURS (task A3).
package auth

import (
	"crypto/rsa"
	"errors"
	"os"
	"time"

	"onprem_release/internal/model"

	"github.com/golang-jwt/jwt/v5"
)

type Claims struct {
	UserID   int    `json:"user_id"`
	Username string `json:"username"`
	Role     string `json:"role"`
	jwt.RegisteredClaims
}

var (
	privateKey *rsa.PrivateKey
	publicKey  *rsa.PublicKey
)

func LoadKeys(privPath, pubPath string) error {
	privPEM, err := os.ReadFile(privPath)
	if err != nil {
		return err
	}
	privateKey, err = jwt.ParseRSAPrivateKeyFromPEM(privPEM)
	if err != nil {
		return err
	}
	pubPEM, err := os.ReadFile(pubPath)
	if err != nil {
		return err
	}
	publicKey, err = jwt.ParseRSAPublicKeyFromPEM(pubPEM)
	return err
}

// TASK A3 — issue and verify tokens. RS256 ONLY.
//
// GenerateToken signs a token for the user with the PRIVATE key (privateKey, loaded
// by LoadKeys). It must set user_id, username, role, iat and exp (now + ttl).
//
// ValidateToken checks a token string with the PUBLIC key (publicKey) and returns its
// claims. It must reject: a bad signature, an expired token, a malformed token,
// and any token whose signing method is not RS256 (look at jwt.WithValidMethods).
// Think about why the "alg" header must never decide how you verify.
// Test it with: go test ./internal/auth -run Token -v

func GenerateToken(user *model.User, ttl time.Duration) (string, error) {
    // Menerima data user dan lama token berlaku.
    // Mengembalikan token string atau error.

    if user == nil {
		// Pastikan data user tersedia sebelum membuat token.
        return "", errors.New("cannot generate a token for a nil user")
        // Kalau user tidak ada, gagalkan proses dan kembalikan error.
    }

    if privateKey == nil {
        // Pastikan private key sudah dimuat lewat LoadKeys.
        return "", errors.New("JWT private key is not loaded")
        // Tanpa private key, token tidak bisa ditandatangani.
    }

    now := time.Now()
    // Ambil waktu saat ini sebagai waktu token dibuat.

    claims := Claims{
        // Siapkan isi/payload JWT.

        UserID:   user.ID,
        // Simpan ID user di token.

        Username: user.Username,
        // Simpan username di token.

        Role:     user.Role,
        // Simpan role user, misalnya admin atau analyst.

        RegisteredClaims: jwt.RegisteredClaims{
            // Isi klaim JWT standar, termasuk waktu terbit dan kedaluwarsa.

            IssuedAt: jwt.NewNumericDate(now),
            // Set iat: waktu token diterbitkan.

            ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
            // Set exp: waktu sekarang ditambah lama token berlaku.
        },
    }

    token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
    // Bentuk JWT dan tentukan algoritma tanda tangannya harus RS256.

    return token.SignedString(privateKey)
    // Tanda tangani token dengan private key, lalu kembalikan hasil dan errornya.
}

func ValidateToken(tokenString string) (*Claims, error) {
    // Menerima token string dan mengembalikan klaimnya atau error.

    if publicKey == nil {
        // Pastikan public key sudah dimuat lewat LoadKeys.
        return nil, errors.New("JWT public key is not loaded")
        // Kalau belum ada public key, token tidak dapat diverifikasi.
    }

    claims := &Claims{}
    // Sediakan tempat untuk menaruh data klaim dari token.

    token, err := jwt.ParseWithClaims(
        tokenString,
        claims,
        func(token *jwt.Token) (any, error) {
            // Fungsi ini menentukan kunci untuk verifikasi tanda tangan token.

            if token.Method != jwt.SigningMethodRS256 {
                // Periksa metode sebenarnya pada token.
                return nil, errors.New("unexpected JWT signing method")
                // Tolak token kalau metodenya bukan RS256.
            }

            return publicKey, nil
            // Berikan public key untuk memeriksa tanda tangan token.
        },
        jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}),
        // Batasi parser agar hanya menerima algoritma RS256.
    )
    // ParseWithClaims membaca token, memeriksa tanda tangannya, dan memvalidasi
    // klaim standar seperti exp (kedaluwarsa).

    if err != nil {
        // Parser mengembalikan error kalau token rusak, tanda tangan salah,
        // algoritma tidak sesuai, atau token kedaluwarsa.
        return nil, err
        // Teruskan error agar pemanggil tahu token tidak valid.
    }

    if !token.Valid {
        // Pemeriksaan tambahan bahwa parser menyatakan token valid.
        return nil, errors.New("invalid JWT")
        // Tolak token yang tidak valid.
    }

    return claims, nil
    // Token valid: kembalikan klaimnya dan tidak ada error.
}