package config

type Config struct {
	DatabaseURL string `envconfig:"DATABASE_URL" required:"true"`
	HTTPPort    int    `envconfig:"HTTP_PORT" default:"8080"`
}
