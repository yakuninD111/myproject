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
	cats      *repository.CategoryRepository
	indexTmpl *template.Template
	addTmpl   *template.Template
	editTmpl  *template.Template
}

func NewHandler(repo *repository.ExpenseRepository, cats *repository.CategoryRepository,
	indexTmpl, addTmpl, editTmpl *template.Template) *Handler {
	return &Handler{repo: repo, cats: cats, indexTmpl: indexTmpl, addTmpl: addTmpl, editTmpl: editTmpl}
}

func (h *Handler) render(w http.ResponseWriter, tmpl *template.Template, data map[string]interface{}) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, "layout", data); err != nil {
		http.Error(w, "Ошибка шаблона", http.StatusInternalServerError)
	}
}

// IndexHandler — список + фильтры из query-параметров
func (h *Handler) IndexHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	q := r.URL.Query()
	categoryID, _ := strconv.Atoi(q.Get("category")) // пусто/мусор → 0 → без фильтра
	from := q.Get("from")
	to := q.Get("to")

	if from != "" {
		if _, err := time.Parse("2006-01-02", from); err != nil {
			http.Error(w, "Неверная дата 'from'", http.StatusBadRequest)
			return
		}
	}
	if to != "" {
		if _, err := time.Parse("2006-01-02", to); err != nil {
			http.Error(w, "Неверная дата 'to'", http.StatusBadRequest)
			return
		}
	}

	expenses, err := h.repo.GetFiltered(categoryID, from, to)
	if err != nil {
		http.Error(w, "Ошибка базы данных", http.StatusInternalServerError)
		return
	}
	categories, err := h.cats.GetAll()
	if err != nil {
		http.Error(w, "Ошибка базы данных", http.StatusInternalServerError)
		return
	}

	var total float64
	for _, e := range expenses {
		total += e.Amount
	}

	h.render(w, h.indexTmpl, map[string]interface{}{
		"Title":            "Список трат",
		"Expenses":         expenses,
		"Total":            total,
		"Categories":       categories,
		"SelectedCategory": categoryID,
		"From":             from,
		"To":               to,
	})
}

// AddPageHandler — форма добавления
func (h *Handler) AddPageHandler(w http.ResponseWriter, r *http.Request) {
	categories, err := h.cats.GetAll()
	if err != nil {
		http.Error(w, "Ошибка базы данных", http.StatusInternalServerError)
		return
	}
	h.render(w, h.addTmpl, map[string]interface{}{
		"Title":      "Добавить трату",
		"Categories": categories,
	})
}

// AddHandler — создание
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
	categoryID, _ := strconv.Atoi(r.FormValue("category_id"))

	if err := h.repo.Create(amount, r.FormValue("description"), date, categoryID); err != nil {
		http.Error(w, "Ошибка сохранения", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// EditPageHandler — форма редактирования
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
	categories, err := h.cats.GetAll()
	if err != nil {
		http.Error(w, "Ошибка базы данных", http.StatusInternalServerError)
		return
	}
	h.render(w, h.editTmpl, map[string]interface{}{
		"Title":      "Редактировать трату",
		"Expense":    expense,
		"Categories": categories,
	})
}

// EditHandler — обновление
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
	categoryID, _ := strconv.Atoi(r.FormValue("category_id"))

	if err := h.repo.Update(id, amount, r.FormValue("description"), date, categoryID); err != nil {
		http.Error(w, "Ошибка обновления", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// DeleteHandler — удаление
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