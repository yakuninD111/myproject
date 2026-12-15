package main

import (
	"database/sql"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"

	"myserver/internal/handlers"
	"myserver/internal/repository"

	_ "modernc.org/sqlite" // драйвер регистрируется через пустой импорт
)

func main() {
	// 1. Открываем базу (файл создастся автоматически при первой записи)
	db, err := sql.Open("sqlite", "expenses.db")
	if err != nil {
		log.Fatalf("Не удалось открыть БД: %v", err)
	}
	defer db.Close()

	db.SetMaxOpenConns(1) // SQLite не любит параллельные записи

	if err := db.Ping(); err != nil {
		log.Fatalf("БД недоступна: %v", err)
	}

	// 2. Выполняем миграцию
	migration, err := os.ReadFile("migrations/001_create_expenses.sql")
	if err != nil {
		log.Fatalf("Не удалось прочитать миграцию: %v", err)
	}
	if _, err := db.Exec(string(migration)); err != nil {
		log.Fatalf("Ошибка миграции: %v", err)
	}

	// 3. Отдельный набор шаблонов для каждой страницы (layout + страница)
	indexTmpl := template.Must(template.ParseFiles(
		"web/templates/layout.html", "web/templates/index.html"))
	addTmpl := template.Must(template.ParseFiles(
		"web/templates/layout.html", "web/templates/add.html"))
	editTmpl := template.Must(template.ParseFiles(
		"web/templates/layout.html", "web/templates/edit.html"))

	// 4. Репозиторий и обработчики
	repo := repository.NewExpenseRepository(db)
	handler := handlers.NewHandler(repo, indexTmpl, addTmpl, editTmpl)

	// 5. Маршруты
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