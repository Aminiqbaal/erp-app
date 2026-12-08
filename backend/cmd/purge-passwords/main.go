// Utilitas sekali jalan: menghapus field "password" (plaintext) dari semua dokumen
// di koleksi `users`. FE lama menyimpan password asli di Firestore.
//
//	go run ./cmd/purge-passwords
package main

import (
	"context"
	"log"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/config"
	"erp-backend/internal/firebase"
)

func main() {
	ctx := context.Background()
	fb, err := firebase.New(ctx, config.Load())
	if err != nil {
		log.Fatal(err)
	}
	defer fb.Close()

	it := fb.Firestore.Collection("users").Documents(ctx)
	defer it.Stop()
	n := 0
	for {
		snap, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			log.Fatal(err)
		}
		if _, ok := snap.Data()["password"]; !ok {
			continue
		}
		if _, err := snap.Ref.Update(ctx, []firestore.Update{{Path: "password", Value: firestore.Delete}}); err != nil {
			log.Fatalf("%s: %v", snap.Ref.ID, err)
		}
		n++
	}
	log.Printf("selesai: %d dokumen dibersihkan", n)
}
