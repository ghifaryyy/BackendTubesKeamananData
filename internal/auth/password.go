package auth

import "golang.org/x/crypto/bcrypt" // Mengimpor bcrypt, algoritma yang dipakai untuk membuat dan mengecek password hash.

// TASK A2 — password hashing.
//
// HashPassword turns a plaintext password into a string you can store in
// users.password_hash. CheckPassword verifies a login attempt against it.
//
// Use bcrypt (golang.org/x/crypto/bcrypt) or Argon2id. Never store a password in
// plaintext and never use a plain fast hash (MD5, SHA-256).
// CheckPassword returns false (not a panic) for a wrong password or a malformed hash.
// Test it with: go test ./internal/auth -run Password -v

func HashPassword(password string) (string, error) {
// Menerima password asli dan mengembalikan hash berbentuk string, atau error jika gagal.
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost) 
	// Mengubah password menjadi byte, lalu membuat hash bcrypt.
    // bcrypt.DefaultCost menentukan tingkat kerja hashing; bcrypt juga memakai salt acak.

	if err != nil {     // Mengecek apakah proses hashing gagal.
		return "", err  // Mengembalikan error ke pemanggil.
	}
	return string(hash), nil     // Mengubah hasil hash menjadi string agar bisa disimpan di database.
}

func CheckPassword(password, hash string) bool {
// Menerima password yang dicoba dan hash dari database; hasilnya true atau false.

	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
	// Membandingkan password yang dicoba dengan hash tersimpan.
    // bcrypt menghasilkan nil jika cocok; jika tidak cocok atau hash rusak, hasilnya false.
}
