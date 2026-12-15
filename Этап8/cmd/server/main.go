package main

import (
	"database/sql"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"

	"myserver/internal/config"
	"myserver/internal/handlers"
	"myserver/internal/repository"

	_ "modernc.org/sqlite"
)

func runMigrations(db *sql.DB) {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (name TEXT PRIMARY KEY)`); err != nil {
		log.Fatalf("Не создать schema_migrations: %v", err)
	}
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil {
		log.Fatalf("Не найти миграции: %v", err)
	}
	sort.Strings(files)

	for _, path := range files {
		name := filepath.Base(path)
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE name = ?", name).Scan(&n); err != nil {
			log.Fatalf("Ошибка журнала миграций: %v", err)
		}
		if n > 0 {
			continue
		}
		body, err := os.ReadFile(path)
		if err != nil {
			log.Fatalf("Не прочитать миграцию %s: %v", name, err)
		}
		if _, err := db.Exec(string(body)); err != nil {
			log.Fatalf("Ошибка миграции %s: %v", name, err)
		}
		if _, err := db.Exec("INSERT INTO schema_migrations (name) VALUES (?)", name); err != nil {
			log.Fatalf("Не записать миграцию %s: %v", name, err)
		}
		log.Printf("Миграция применена: %s", name)
	}
}

// methodRouter — GET/POST на одном пути, остальное 405
func methodRouter(get, post http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			get(w, r)
		case http.MethodPost:
			post(w, r)
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		}
	}
}

// ---------- middleware логирования ----------

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s -> %d (%s)", r.Method, r.URL.RequestURI(), rec.status, time.Since(start).Round(time.Microsecond))
	})
}

func main() {
	cfg := config.Load()

	db, err := sql.Open("sqlite", cfg.DBPath)
	if err != nil {
		log.Fatalf("Не удалось открыть БД: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		log.Fatalf("БД недоступна: %v", err)
	}
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		log.Fatalf("Не включить foreign_keys: %v", err)
	}

	runMigrations(db)

	parse := func(page string) *template.Template {
		return template.Must(template.ParseFiles(
			"web/templates/layout.html", "web/templates/"+page))
	}
	indexTmpl := parse("index.html")
	addTmpl := parse("add.html")
	editTmpl := parse("edit.html")
	loginTmpl := parse("login.html")
	registerTmpl := parse("register.html")
	statsTmpl := parse("stats.html")
	notFoundTmpl := parse("404.html")
	errorTmpl := parse("500.html")

	repo := repository.NewExpenseRepository(db)
	cats := repository.NewCategoryRepository(db)
	users := repository.NewUserRepository(db)
	sessions := repository.NewSessionRepository(db)
	h := handlers.NewHandler(repo, cats, users, sessions,
		indexTmpl, addTmpl, editTmpl, loginTmpl, registerTmpl, statsTmpl,
		notFoundTmpl, errorTmpl, cfg.SessionSecret)

	mux := http.NewServeMux()

	// Публичные маршруты
	mux.HandleFunc("/register", methodRouter(h.RegisterPageHandler, h.RegisterHandler))
	mux.HandleFunc("/login", methodRouter(h.LoginPageHandler, h.LoginHandler))
	mux.HandleFunc("/logout", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		h.LogoutHandler(w, r)
	})

	// Защищённые маршруты
	mux.HandleFunc("/", h.RequireAuth(h.IndexHandler))
	mux.HandleFunc("/add", h.RequireAuth(methodRouter(h.AddPageHandler, h.AddHandler)))
	mux.HandleFunc("/edit", h.RequireAuth(methodRouter(h.EditPageHandler, h.EditHandler)))
	mux.HandleFunc("/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		h.RequireAuth(h.DeleteHandler)(w, r)
	})

	// Статистика
	mux.HandleFunc("/stats", h.RequireAuth(h.StatsPageHandler))
	mux.HandleFunc("/api/stats/by-category", h.RequireAuth(h.StatsByCategoryHandler))
	mux.HandleFunc("/api/stats/by-month", h.RequireAuth(h.StatsByMonthHandler))

	// Экспорт CSV (только свои траты)
	mux.HandleFunc("/export", h.RequireAuth(h.ExportHandler))

	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("web/static"))))

	// логирование (снаружи) -> recover -> маршруты
	var handler http.Handler = mux
	handler = h.Recover(handler)
	handler = loggingMiddleware(handler)

	fmt.Println("Сервер запущен на http://localhost:" + cfg.Port)
	log.Fatal(http.ListenAndServe(":"+cfg.Port, handler))
}