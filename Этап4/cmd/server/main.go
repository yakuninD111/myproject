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

	// SQLite по умолчанию НЕ проверяет внешние ключи — включаем
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		log.Fatalf("Не включить foreign_keys: %v", err)
	}

	runMigrations(db)

	indexTmpl := template.Must(template.ParseFiles(
		"web/templates/layout.html", "web/templates/index.html"))
	addTmpl := template.Must(template.ParseFiles(
		"web/templates/layout.html", "web/templates/add.html"))
	editTmpl := template.Must(template.ParseFiles(
		"web/templates/layout.html", "web/templates/edit.html"))

	repo := repository.NewExpenseRepository(db)
	cats := repository.NewCategoryRepository(db)
	handler := handlers.NewHandler(repo, cats, indexTmpl, addTmpl, editTmpl)

	http.HandleFunc("/", handler.IndexHandler)

	http.HandleFunc("/add", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			handler.AddPageHandler(w, r)
		case http.MethodPost:
			handler.AddHandler(w, r)
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		}
	})

	http.HandleFunc("/edit", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			handler.EditPageHandler(w, r)
		case http.MethodPost:
			handler.EditHandler(w, r)
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		}
	})

	http.HandleFunc("/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		handler.DeleteHandler(w, r)
	})

	fileServer := http.FileServer(http.Dir("web/static"))
	http.Handle("/static/", http.StripPrefix("/static/", fileServer))

	fmt.Println("Сервер запущен на http://localhost:8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}