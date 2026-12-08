package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"cloud.google.com/go/firestore"
	"firebase.google.com/go/v4/auth"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"erp-backend/internal/models"
)

type ctxKey struct{}

// User adalah identitas pemanggil yang sudah terverifikasi lewat Firebase ID token.
type User struct {
	UID      string
	Email    string
	RoleName string // sudah dinormalisasi; kosong jika profil belum ada di Firestore
	Status   string // active | pending | rejected | inactive (profil belum ada = pending)
}

func (u *User) IsAdmin() bool      { return models.IsAdminRole(u.RoleName) }
func (u *User) IsSuperAdmin() bool { return u.RoleName == models.RoleSuperAdmin }
func (u *User) IsManager() bool    { return u.RoleName == models.RoleManager }
func (u *User) IsKaryawan() bool   { return u.RoleName == models.RoleKaryawan }

// WithUser menyisipkan user ke context (dipakai proses terjadwal yang berjalan tanpa request HTTP).
func WithUser(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

// FromContext mengambil user yang diset oleh Authenticate.
func FromContext(ctx context.Context) *User {
	u, _ := ctx.Value(ctxKey{}).(*User)
	return u
}

type Authenticator struct {
	Auth *auth.Client
	FS   *firestore.Client
}

var errNoToken = errors.New("missing bearer token")

// Verify memverifikasi header "Authorization: Bearer <Firebase ID token>"
// dan memuat role terbaru dari koleksi users.
func (a *Authenticator) Verify(r *http.Request) (*User, error) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return nil, errNoToken
	}
	tok, err := a.Auth.VerifyIDToken(r.Context(), strings.TrimSpace(strings.TrimPrefix(h, "Bearer ")))
	if err != nil {
		return nil, fmt.Errorf("invalid token: %w", err)
	}
	email, _ := tok.Claims["email"].(string)
	u := &User{UID: tok.UID, Email: email, Status: models.StatusPending}

	snap, err := a.FS.Collection("users").Doc(tok.UID).Get(r.Context())
	if err != nil && status.Code(err) != codes.NotFound {
		return nil, fmt.Errorf("load profile: %w", err)
	}
	if err == nil {
		if rn, ok := snap.Data()["role_name"].(string); ok {
			u.RoleName = models.NormalizeRole(rn)
		}
		st, _ := snap.Data()["status"].(string)
		u.Status = models.NormalizeStatus(st)
	}
	return u, nil
}

// Authenticate mewajibkan token valid.
func (a *Authenticator) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, err := a.Verify(r)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		// Akun yang belum aktif hanya boleh membaca profilnya sendiri (GET /api/me),
		// agar FE bisa menampilkan status "menunggu persetujuan" / "dinonaktifkan".
		if u.Status != models.StatusActive && !(r.Method == http.MethodGet && r.URL.Path == "/api/me") {
			writeErr(w, http.StatusForbidden, inactiveMessage(u.Status))
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	})
}

func inactiveMessage(st string) string {
	switch st {
	case models.StatusRejected:
		return "pendaftaran akun Anda ditolak"
	case models.StatusInactive:
		return "akun Anda dinonaktifkan; hubungi Super Admin"
	default:
		return "akun Anda menunggu persetujuan Super Admin"
	}
}

// Optional memasang user bila token valid, tetapi tidak menolak request tanpa token.
func (a *Authenticator) Optional(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, err := a.Verify(r); err == nil {
			r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, u))
		}
		next.ServeHTTP(w, r)
	})
}

// RequireAdmin membatasi handler untuk role super_admin / admin.
func RequireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if u := FromContext(r.Context()); u == nil || !u.IsAdmin() {
			writeErr(w, http.StatusForbidden, "akses ditolak: membutuhkan role admin")
			return
		}
		next(w, r)
	}
}

// RequireSuperAdmin membatasi handler untuk role super_admin.
func RequireSuperAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if u := FromContext(r.Context()); u == nil || !u.IsSuperAdmin() {
			writeErr(w, http.StatusForbidden, "akses ditolak: membutuhkan role super_admin")
			return
		}
		next(w, r)
	}
}

// DenyRole menolak role tertentu (mis. karyawan tidak boleh membuka data penjualan/pembelian).
func DenyRole(role string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if u := FromContext(r.Context()); u == nil || u.RoleName == role {
			writeErr(w, http.StatusForbidden, "akses ditolak untuk role Anda")
			return
		}
		next(w, r)
	}
}

// RequireRoles hanya mengizinkan salah satu dari role yang disebut.
func RequireRoles(next http.HandlerFunc, roles ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := FromContext(r.Context())
		if u != nil {
			for _, ro := range roles {
				if u.RoleName == ro {
					next(w, r)
					return
				}
			}
		}
		writeErr(w, http.StatusForbidden, "akses ditolak: role Anda tidak memiliki izin untuk aksi ini")
	}
}
