package handlers

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"cloud.google.com/go/firestore"
	"firebase.google.com/go/v4/auth"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Handler menampung dependensi Firebase untuk semua endpoint.
type Handler struct {
	Auth *auth.Client
	FS   *firestore.Client
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("encode response: %v", err)
	}
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// serverError mencatat detail error di log tetapi tidak membocorkannya ke klien.
func serverError(w http.ResponseWriter, err error) {
	log.Printf("error: %v", err)
	writeError(w, http.StatusInternalServerError, "terjadi kesalahan pada server")
}

func decode(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return errors.New("body JSON tidak valid")
	}
	return nil
}

func isNotFound(err error) bool { return status.Code(err) == codes.NotFound }

// snapToMap mengubah dokumen Firestore menjadi map JSON, dengan "id" = document ID.
// Field legacy "password" (FE lama menyimpannya plaintext) tidak pernah dikirim ke klien.
func snapToMap(s *firestore.DocumentSnapshot) map[string]any {
	m := s.Data()
	if m == nil {
		m = map[string]any{}
	}
	delete(m, "password")
	m["id"] = s.Ref.ID
	return m
}

func isAuthNotFound(err error) bool { return auth.IsUserNotFound(err) }
