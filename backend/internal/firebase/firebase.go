package firebase

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"cloud.google.com/go/firestore"
	fb "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/auth"
	"google.golang.org/api/option"

	"erp-backend/internal/config"
)

type Clients struct {
	Auth      *auth.Client
	Firestore *firestore.Client
}

func resolveCredentialsJSON(raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	// Jika diawali '{', anggap sebagai JSON string langsung.
	if strings.HasPrefix(trimmed, "{") {
		return []byte(trimmed), nil
	}
	// Jika bukan JSON mentah, coba decode sebagai base64.
	decoded, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, fmt.Errorf("decode FIREBASE_SERVICE_ACCOUNT base64: %w", err)
	}
	return decoded, nil
}

// New memakai FIREBASE_SERVICE_ACCOUNT (JSON atau base64), lalu fallback ke
// GOOGLE_APPLICATION_CREDENTIALS atau Application Default Credentials.
func New(ctx context.Context, cfg config.Config) (*Clients, error) {
	var opts []option.ClientOption

	if cfg.ServiceAccountJSON != "" {
		credBytes, err := resolveCredentialsJSON(cfg.ServiceAccountJSON)
		if err != nil {
			return nil, err
		}
		if len(credBytes) > 0 {
			opts = append(opts, option.WithCredentialsJSON(credBytes))
		}
	} else if cfg.CredentialsFile != "" {
		opts = append(opts, option.WithCredentialsFile(cfg.CredentialsFile))
	}

	app, err := fb.NewApp(ctx, &fb.Config{ProjectID: cfg.ProjectID}, opts...)
	if err != nil {
		return nil, fmt.Errorf("init firebase app: %w", err)
	}
	a, err := app.Auth(ctx)
	if err != nil {
		return nil, fmt.Errorf("init auth: %w", err)
	}
	f, err := app.Firestore(ctx)
	if err != nil {
		return nil, fmt.Errorf("init firestore: %w", err)
	}
	return &Clients{Auth: a, Firestore: f}, nil
}

func (c *Clients) Close() error {
	if c == nil || c.Firestore == nil {
		return nil
	}
	return c.Firestore.Close()
}
