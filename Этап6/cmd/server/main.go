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

func main() {
	db, err := sql.Open("sqlite", "expenses.db")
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

	repo := repository.NewExpenseRepository(db)
	cats := repository.NewCategoryRepository(db)
	users := repository.NewUserRepository(db)
	sessions := repository.NewSessionRepository(db)
	h := handlers.NewHandler(repo, cats, users, sessions,
		indexTmpl, addTmpl, editTmpl, loginTmpl, registerTmpl, statsTmpl)

	// Публичные маршруты
	http.HandleFunc("/register", methodRouter(h.RegisterPageHandler, h.RegisterHandler))
	http.HandleFunc("/login", methodRouter(h.LoginPageHandler, h.LoginHandler))
	http.HandleFunc("/logout", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		h.LogoutHandler(w, r)
	})

	// Защищённые маршруты — только через middleware
	http.HandleFunc("/", h.RequireAuth(h.IndexHandler))
	http.HandleFunc("/add", h.RequireAuth(methodRouter(h.AddPageHandler, h.AddHandler)))
	http.HandleFunc("/edit", h.RequireAuth(methodRouter(h.EditPageHandler, h.EditHandler)))
	http.HandleFunc("/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		h.RequireAuth(h.DeleteHandler)(w, r)
	})

	// Этап 6: статистика (страница + JSON API) — тоже защищены!
	http.HandleFunc("/stats", h.RequireAuth(h.StatsPageHandler))
	http.HandleFunc("/api/stats/by-category", h.RequireAuth(h.StatsByCategoryHandler))
	http.HandleFunc("/api/stats/by-month", h.RequireAuth(h.StatsByMonthHandler))

	fileServer := http.FileServer(http.Dir("web/static"))
	http.Handle("/static/", http.StripPrefix("/static/", fileServer))

	fmt.Println("Сервер запущен на http://localhost:8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}