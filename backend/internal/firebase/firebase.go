package firebase

import (
	"context"
	"fmt"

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

// New memakai service account dari GOOGLE_APPLICATION_CREDENTIALS
// (atau Application Default Credentials bila berjalan di GCP).
func New(ctx context.Context, cfg config.Config) (*Clients, error) {
	var opts []option.ClientOption
	if cfg.CredentialsFile != "" {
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

func (c *Clients) Close() error { return c.Firestore.Close() }
