package handlers

import (
	"context"
	"encoding/json"
	"html/template"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"myserver/internal/repository"
)

type Handler struct {
	repo         *repository.ExpenseRepository
	cats         *repository.CategoryRepository
	users        *repository.UserRepository
	sessions     *repository.SessionRepository
	indexTmpl    *template.Template
	addTmpl      *template.Template
	editTmpl     *template.Template
	loginTmpl    *template.Template
	registerTmpl *template.Template
	statsTmpl    *template.Template
}

func NewHandler(repo *repository.ExpenseRepository, cats *repository.CategoryRepository,
	users *repository.UserRepository, sessions *repository.SessionRepository,
	indexTmpl, addTmpl, editTmpl, loginTmpl, registerTmpl, statsTmpl *template.Template) *Handler {
	return &Handler{
		repo: repo, cats: cats, users: users, sessions: sessions,
		indexTmpl: indexTmpl, addTmpl: addTmpl, editTmpl: editTmpl,
		loginTmpl: loginTmpl, registerTmpl: registerTmpl, statsTmpl: statsTmpl,
	}
}

// ---------- контекст ----------

type ctxKey string

const userIDKey ctxKey = "userID"

// UserIDFromContext — ID пользователя, положенный middleware
func UserIDFromContext(r *http.Request) int {
	if v, ok := r.Context().Value(userIDKey).(int); ok {
		return v
	}
	return 0
}

// ---------- cookie ----------

func setSessionCookie(w http.ResponseWriter, id string) {
	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    id,
		Path:     "/",
		MaxAge:   7 * 24 * 3600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
	})
}

// ---------- middleware ----------

// RequireAuth — пропускает только авторизованных
func (h *Handler) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("session")
		if err != nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		userID, err := h.sessions.GetUserID(cookie.Value)
		if err != nil || userID == 0 {
			clearSessionCookie(w)
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		ctx := context.WithValue(r.Context(), userIDKey, userID)
		next(w, r.WithContext(ctx))
	}
}

// ---------- общие помощники ----------

func (h *Handler) render(w http.ResponseWriter, tmpl *template.Template, data map[string]interface{}) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, "layout", data); err != nil {
		http.Error(w, "Ошибка шаблона", http.StatusInternalServerError)
	}
}

// baseData — общие данные для layout (шапка зависит от входа)
func (h *Handler) baseData(r *http.Request) map[string]interface{} {
	data := map[string]interface{}{"LoggedIn": false}
	if uid := UserIDFromContext(r); uid > 0 {
		data["LoggedIn"] = true
		if u, err := h.users.GetByID(uid); err == nil {
			data["UserEmail"] = u.Email
		}
	}
	return data
}

// ---------- регистрация ----------

func (h *Handler) RegisterPageHandler(w http.ResponseWriter, r *http.Request) {
	h.render(w, h.registerTmpl, h.baseData(r))
}

func (h *Handler) RegisterHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Ошибка формы", http.StatusBadRequest)
		return
	}
	email := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")

	data := h.baseData(r)
	data["Email"] = email

	if _, err := mail.ParseAddress(email); err != nil {
		data["Error"] = "Некорректный email"
		h.render(w, h.registerTmpl, data)
		return
	}
	if len(password) < 6 {
		data["Error"] = "Пароль должен быть не короче 6 символов"
		h.render(w, h.registerTmpl, data)
		return
	}
	if _, err := h.users.GetByEmail(email); err == nil {
		data["Error"] = "Этот email уже зарегистрирован"
		h.render(w, h.registerTmpl, data)
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		http.Error(w, "Ошибка сервера", http.StatusInternalServerError)
		return
	}
	if err := h.users.Create(email, string(hash)); err != nil {
		http.Error(w, "Ошибка сохранения", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// ---------- вход ----------

func (h *Handler) LoginPageHandler(w http.ResponseWriter, r *http.Request) {
	h.render(w, h.loginTmpl, h.baseData(r))
}

func (h *Handler) LoginHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Ошибка формы", http.StatusBadRequest)
		return
	}
	email := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")

	data := h.baseData(r)
	data["Email"] = email

	user, err := h.users.GetByEmail(email)
	if err != nil {
		data["Error"] = "Неверный email или пароль"
		h.render(w, h.loginTmpl, data)
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		data["Error"] = "Неверный email или пароль"
		h.render(w, h.loginTmpl, data)
		return
	}

	sessionID, err := h.sessions.Create(user.ID)
	if err != nil {
		http.Error(w, "Ошибка сервера", http.StatusInternalServerError)
		return
	}
	setSessionCookie(w, sessionID)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// ---------- выход ----------

func (h *Handler) LogoutHandler(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie("session"); err == nil {
		h.sessions.Delete(cookie.Value)
	}
	clearSessionCookie(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// ---------- траты (только свои) ----------

func (h *Handler) IndexHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	userID := UserIDFromContext(r)

	q := r.URL.Query()
	categoryID, _ := strconv.Atoi(q.Get("category"))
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

	expenses, err := h.repo.GetFiltered(userID, categoryID, from, to)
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

	data := h.baseData(r)
	data["Title"] = "Список трат"
	data["Expenses"] = expenses
	data["Total"] = total
	data["Categories"] = categories
	data["SelectedCategory"] = categoryID
	data["From"] = from
	data["To"] = to
	h.render(w, h.indexTmpl, data)
}

func (h *Handler) AddPageHandler(w http.ResponseWriter, r *http.Request) {
	categories, err := h.cats.GetAll()
	if err != nil {
		http.Error(w, "Ошибка базы данных", http.StatusInternalServerError)
		return
	}
	data := h.baseData(r)
	data["Title"] = "Добавить трату"
	data["Categories"] = categories
	h.render(w, h.addTmpl, data)
}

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

	if err := h.repo.Create(UserIDFromContext(r), amount, r.FormValue("description"), date, categoryID); err != nil {
		http.Error(w, "Ошибка сохранения", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *Handler) EditPageHandler(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.URL.Query().Get("id"))
	if err != nil {
		http.Error(w, "Неверный id", http.StatusBadRequest)
		return
	}
	expense, err := h.repo.GetByID(id, UserIDFromContext(r))
	if err != nil {
		http.NotFound(w, r) // чужая трата = не найдена
		return
	}
	categories, err := h.cats.GetAll()
	if err != nil {
		http.Error(w, "Ошибка базы данных", http.StatusInternalServerError)
		return
	}
	data := h.baseData(r)
	data["Title"] = "Редактировать трату"
	data["Expense"] = expense
	data["Categories"] = categories
	h.render(w, h.editTmpl, data)
}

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

	if err := h.repo.Update(id, UserIDFromContext(r), amount, r.FormValue("description"), date, categoryID); err != nil {
		http.Error(w, "Ошибка обновления", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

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
	if err := h.repo.Delete(id, UserIDFromContext(r)); err != nil {
		http.Error(w, "Ошибка удаления", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// ---------- Этап 6: статистика ----------

// StatsPageHandler — HTML-страница с двумя графиками
func (h *Handler) StatsPageHandler(w http.ResponseWriter, r *http.Request) {
	data := h.baseData(r)
	data["Title"] = "Статистика расходов"
	h.render(w, h.statsTmpl, data)
}

// StatsByCategoryHandler — JSON: сумма по категориям за период ?from=&to=
func (h *Handler) StatsByCategoryHandler(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r)
	q := r.URL.Query()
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

	stats, err := h.repo.GetStatsByCategory(userID, from, to)
	if err != nil {
		http.Error(w, "Ошибка базы данных", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(stats)
}

// StatsByMonthHandler — JSON: сумма по месяцам за год ?year= (пусто = все годы)
func (h *Handler) StatsByMonthHandler(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r)
	year := strings.TrimSpace(r.URL.Query().Get("year"))
	if year != "" {
		if len(year) != 4 {
			http.Error(w, "Неверный год", http.StatusBadRequest)
			return
		}
		if _, err := strconv.Atoi(year); err != nil {
			http.Error(w, "Неверный год", http.StatusBadRequest)
			return
		}
	}

	stats, err := h.repo.GetStatsByMonth(userID, year)
	if err != nil {
		http.Error(w, "Ошибка базы данных", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(stats)
}