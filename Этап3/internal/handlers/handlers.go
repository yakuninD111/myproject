package handlers

import (
	"html/template"
	"net/http"
	"strconv"
	"time"

	"myserver/internal/repository"
)

type Handler struct {
	repo      *repository.ExpenseRepository
	indexTmpl *template.Template
	addTmpl   *template.Template
	editTmpl  *template.Template
}

func NewHandler(repo *repository.ExpenseRepository, indexTmpl, addTmpl, editTmpl *template.Template) *Handler {
	return &Handler{
		repo:      repo,
		indexTmpl: indexTmpl,
		addTmpl:   addTmpl,
		editTmpl:  editTmpl,
	}
}

func (h *Handler) render(w http.ResponseWriter, tmpl *template.Template, data map[string]interface{}) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, "layout", data); err != nil {
		http.Error(w, "Ошибка шаблона", http.StatusInternalServerError)
	}
}

// IndexHandler — список трат (GET /)
func (h *Handler) IndexHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	expenses, err := h.repo.GetAll()
	if err != nil {
		http.Error(w, "Ошибка базы данных", http.StatusInternalServerError)
		return
	}

	var total float64
	for _, e := range expenses {
		total += e.Amount
	}

	h.render(w, h.indexTmpl, map[string]interface{}{
		"Title":    "Список трат",
		"Expenses": expenses,
		"Total":    total,
	})
}

// AddPageHandler — форма добавления (GET /add)
func (h *Handler) AddPageHandler(w http.ResponseWriter, r *http.Request) {
	h.render(w, h.addTmpl, map[string]interface{}{
		"Title": "Добавить трату",
	})
}

// AddHandler — создание траты (POST /add)
func (h *Handler) AddHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Ошибка формы", http.StatusBadRequest)
		return
	}

	amount, err := strconv.ParseFloat(r.FormValue("amount"), 64)
	if err != nil {
		http.Error(w, "Неверная сумма", http.StatusBadRequest)
		return
	}

	date, err := time.Parse("2006-01-02", r.FormValue("date"))
	if err != nil {
		http.Error(w, "Неверная дата", http.StatusBadRequest)
		return
	}

	if err := h.repo.Create(amount, r.FormValue("description"), date); err != nil {
		http.Error(w, "Ошибка сохранения", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// EditPageHandler — форма редактирования (GET /edit?id=N)
func (h *Handler) EditPageHandler(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.URL.Query().Get("id"))
	if err != nil {
		http.Error(w, "Неверный id", http.StatusBadRequest)
		return
	}

	expense, err := h.repo.GetByID(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	h.render(w, h.editTmpl, map[string]interface{}{
		"Title":   "Редактировать трату",
		"Expense": expense,
	})
}

// EditHandler — обновление траты (POST /edit)
func (h *Handler) EditHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Ошибка формы", http.StatusBadRequest)
		return
	}

	id, err := strconv.Atoi(r.FormValue("id"))
	if err != nil {
		http.Error(w, "Неверный id", http.StatusBadRequest)
		return
	}

	amount, err := strconv.ParseFloat(r.FormValue("amount"), 64)
	if err != nil {
		http.Error(w, "Неверная сумма", http.StatusBadRequest)
		return
	}

	date, err := time.Parse("2006-01-02", r.FormValue("date"))
	if err != nil {
		http.Error(w, "Неверная дата", http.StatusBadRequest)
		return
	}

	if err := h.repo.Update(id, amount, r.FormValue("description"), date); err != nil {
		http.Error(w, "Ошибка обновления", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// DeleteHandler — удаление траты (POST /delete)
func (h *Handler) DeleteHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Ошибка формы", http.StatusBadRequest)
		return
	}

	id, err := strconv.Atoi(r.FormValue("id"))
	if err != nil {
		http.Error(w, "Неверный id", http.StatusBadRequest)
		return
	}

	if err := h.repo.Delete(id); err != nil {
		http.Error(w, "Ошибка удаления", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/", http.StatusSeeOther)
}