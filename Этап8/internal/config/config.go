package config

import (
	"log"
	"os"

	"github.com/joho/godotenv"
)

// Config — параметры запуска приложения из окружения / .env
type Config struct {
	Port          string
	DBPath        string
	SessionSecret string
}

// Load читает .env (если есть) и переменные окружения.
// Реальные переменные окружения имеют приоритет над .env.
func Load() Config {
	// .env необязателен: без файла берём то, что задано в окружении.
	// godotenv.Load НЕ перезаписывает уже установленные переменные.
	_ = godotenv.Load()

	cfg := Config{
		Port:          getenv("PORT", "8080"),
		DBPath:        getenv("DB_PATH", "expenses.db"),
		SessionSecret: os.Getenv("SESSION_SECRET"),
	}
	if cfg.SessionSecret == "" {
		log.Fatal("SESSION_SECRET не задан: создайте .env (см. README) или задайте переменную окружения")
	}
	return cfg
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}