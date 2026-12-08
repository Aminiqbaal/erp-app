package config

import (
	"os"
	"strings"
)

type Config struct {
	Port               string
	ProjectID          string
	CredentialsFile    string
	ServiceAccountJSON string
	AllowedOrigins     []string
}

func Load() Config {
	origins := []string{}
	for _, o := range strings.Split(getenv("CORS_ALLOWED_ORIGINS", "http://localhost:5173"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			origins = append(origins, o)
		}
	}
	return Config{
		Port:               getenv("PORT", "8080"),
		ProjectID:          getenv("FIREBASE_PROJECT_ID", "db-erp-45207"),
		CredentialsFile:    os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"),
		ServiceAccountJSON: os.Getenv("FIREBASE_SERVICE_ACCOUNT"),
		AllowedOrigins:     origins,
	}
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
