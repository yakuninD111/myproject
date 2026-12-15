package handlers

import (
	"context"
	"encoding/json"
	"html/template"
	"log"
	"math"
	"net/http"
	"net/mail"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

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
	error404Tmpl *template.Template
	error500Tmpl *template.Template
}

func NewHandler(repo *repository.ExpenseRepository, cats *repository.CategoryRepository,
	users *repository.UserRepository, sessions *repository.SessionRepository,
	indexTmpl, addTmpl, editTmpl, loginTmpl, registerTmpl, statsTmpl,
	error404Tmpl, error500Tmpl *template.Template) *Handler {
	return &Handler{
		repo: repo, cats: cats, users: users, sessions: sessions,
		indexTmpl: indexTmpl, addTmpl: addTmpl, editTmpl: editTmpl,
		loginTmpl: loginTmpl, registerTmpl: registerTmpl, statsTmpl: statsTmpl,
		error404Tmpl: error404Tmpl, error500Tmpl: error500Tmpl,
	}
}

// ---------- контекст ----------

type ctxKey string

const userIDKey ctxKey = "userID"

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

// ---------- middleware: авторизация ----------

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

// ---------- middleware: логирование и recover (этап 7) ----------

// statusWriter перехватывает код статуса, чтобы логгер знал, что ответило приложение.
type statusWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *statusWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.status = code
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.status = http.StatusOK
		w.wroteHeader = true
	}
	return w.ResponseWriter.Write(b)
}

// LoggingMiddleware — метод, путь, статус, длительность каждого запроса.
func LoggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		defer func() {
			status := sw.status
			if status == 0 {
				status = http.StatusOK
			}
			log.Printf("%s %s -> %d (%s)", r.Method, r.URL.RequestURI(), status, time.Since(start).Round(time.Microsecond))
		}()
		next.ServeHTTP(sw, r)
	})
}

// RecoverMiddleware — ловит панику, пишет стек в лог и отдаёт страницу 500.
func (h *Handler) RecoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("ПАНИКА %s %s: %v\n%s", r.Method, r.URL.Path, rec, debug.Stack())
				// Если ответ уже начал отправляться, менять код/тело поздно.
				if sw, ok := w.(*statusWriter); ok && sw.wroteHeader {
					return
				}
				h.serverError(w, r)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// ---------- общие помощники ----------

func (h *Handler) render(w http.ResponseWriter, tmpl *template.Template, data map[string]interface{}) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, "layout", data); err != nil {
		log.Printf("Ошибка шаблона: %v", err)
	}
}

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

// ---------- кастомные страницы ошибок (этап 7) ----------

func (h *Handler) renderErrorPage(w http.ResponseWriter, r *http.Request, tmpl *template.Template, status int, title string) {
	data := h.baseData(r)
	data["Title"] = title
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := tmpl.ExecuteTemplate(w, "layout", data); err != nil {
		log.Printf("Ошибка шаблона страницы ошибки: %v", err)
	}
}

func (h *Handler) notFound(w http.ResponseWriter, r *http.Request) {
	h.renderErrorPage(w, r, h.error404Tmpl, http.StatusNotFound, "Страница не найдена")
}

func (h *Handler) serverError(w http.ResponseWriter, r *http.Request) {
	h.renderErrorPage(w, r, h.error500Tmpl, http.StatusInternalServerError, "Внутренняя ошибка сервера")
}

// ---------- валидация формы траты (этап 7) ----------

// expenseForm — «сырые» значения полей для повторного показа формы.
type expenseForm struct {
	Amount      string
	Description string
	Date        string
	CategoryID  string
}

// expenseValues — проверенные/распарсенные значения.
type expenseValues struct {
	Amount      float64
	Description string
	Date        time.Time
	CategoryID  int
}

// validateExpenseForm возвращает значения, сырую форму, текст ошибки валидации
// (пусто = всё хорошо) и отдельную ошибку БД (для 500).
func (h *Handler) validateExpenseForm(r *http.Request) (expenseValues, expenseForm, string, error) {
	form := expenseForm{
		Amount:      strings.TrimSpace(r.FormValue("amount")),
		Description: strings.TrimSpace(r.FormValue("description")),
		Date:        strings.TrimSpace(r.FormValue("date")),
		CategoryID:  strings.TrimSpace(r.FormValue("category_id")),
	}
	var vals expenseValues

	// Сумма: число, положительное, не NaN/Inf, не запредельное.
	amountStr := strings.Replace(form.Amount, ",", ".", 1) // допускаем запятую как разделитель
	amount, err := strconv.ParseFloat(amountStr, 64)
	if err != nil || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return vals, form, "Сумма должна быть числом (например 123.45)", nil
	}
	if amount <= 0 {
		return vals, form, "Сумма должна быть больше нуля", nil
	}
	if amount > 1_000_000_000 {
		return vals, form, "Сумма слишком большая (максимум 1 000 000 000)", nil
	}
	vals.Amount = amount

	// Описание: обязательное, ограниченной длины.
	if form.Description == "" {
		return vals, form, "Описание не может быть пустым", nil
	}
	if utf8.RuneCountInString(form.Description) > 200 {
		return vals, form, "Описание не должно быть длиннее 200 символов", nil
	}
	vals.Description = form.Description

	// Дата: строгий формат + разумный диапазон лет.
	date, err := time.Parse("2006-01-02", form.Date)
	if err != nil {
		return vals, form, "Неверная дата: используйте формат ГГГГ-ММ-ДД", nil
	}
	if date.Year() < 2000 || date.Year() > 2100 {
		return vals, form, "Дата вне допустимого диапазона (2000–2100 годы)", nil
	}
	vals.Date = date

	// Категория: необязательная, но если указана — должна существовать.
	vals.CategoryID = 0
	if form.CategoryID != "" && form.CategoryID != "0" {
		id, err := strconv.Atoi(form.CategoryID)
		if err != nil || id < 0 {
			return vals, form, "Некорректная категория", nil
		}
		cats, err := h.cats.GetAll()
		if err != nil {
			return vals, form, "", err
		}
		found := false
		for _, c := range cats {
			if c.ID == id {
				found = true
				break
			}
		}
		if !found {
			return vals, form, "Выбранная категория не существует", nil
		}
		vals.CategoryID = id
	}

	return vals, form, "", nil
}

func (h *Handler) renderAddForm(w http.ResponseWriter, r *http.Request, form expenseForm, errMsg string) {
	cats, err := h.cats.GetAll()
	if err != nil {
		h.serverError(w, r)
		return
	}
	data := h.baseData(r)
	data["Title"] = "Добавить трату"
	data["Categories"] = cats
	data["Form"] = form
	data["Error"] = errMsg
	h.render(w, h.addTmpl, data)
}

func (h *Handler) renderEditForm(w http.ResponseWriter, r *http.Request, id int, form expenseForm, errMsg string) {
	cats, err := h.cats.GetAll()
	if err != nil {
		h.serverError(w, r)
		return
	}
	data := h.baseData(r)
	data["Title"] = "Редактировать трату"
	data["Categories"] = cats
	data["ID"] = id
	data["Form"] = form
	data["Error"] = errMsg
	h.render(w, h.editTmpl, data)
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
		h.serverError(w, r)
		return
	}
	if err := h.users.Create(email, string(hash)); err != nil {
		h.serverError(w, r)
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
		h.serverError(w, r)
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

// ---------- траты ----------

func (h *Handler) IndexHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		h.notFound(w, r)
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
		h.serverError(w, r)
		return
	}
	categories, err := h.cats.GetAll()
	if err != nil {
		h.serverError(w, r)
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
	form := expenseForm{
		Date:       time.Now().Format("2006-01-02"),
		CategoryID: "0",
	}
	h.renderAddForm(w, r, form, "")
}

func (h *Handler) AddHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.renderAddForm(w, r, expenseForm{}, "Не удалось разобрать форму")
		return
	}
	vals, form, msg, err := h.validateExpenseForm(r)
	if err != nil {
		h.serverError(w, r)
		return
	}
	if msg != "" {
		h.renderAddForm(w, r, form, msg)
		return
	}
	if err := h.repo.Create(UserIDFromContext(r), vals.Amount, vals.Description, vals.Date, vals.CategoryID); err != nil {
		h.serverError(w, r)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *Handler) EditPageHandler(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.URL.Query().Get("id"))
	if err != nil {
		h.notFound(w, r)
		return
	}
	e, err := h.repo.GetByID(id, UserIDFromContext(r))
	if err != nil {
		h.notFound(w, r) // чужая трата = не найдена
		return
	}
	form := expenseForm{
		Amount:      strconv.FormatFloat(e.Amount, 'f', 2, 64),
		Description: e.Description,
		Date:        e.Date.Format("2006-01-02"),
		CategoryID:  strconv.Itoa(e.CategoryID),
	}
	h.renderEditForm(w, r, id, form, "")
}

func (h *Handler) EditHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.notFound(w, r)
		return
	}
	id, err := strconv.Atoi(r.FormValue("id"))
	if err != nil {
		h.notFound(w, r)
		return
	}
	vals, form, msg, err := h.validateExpenseForm(r)
	if err != nil {
		h.serverError(w, r)
		return
	}
	if msg != "" {
		h.renderEditForm(w, r, id, form, msg)
		return
	}
	if err := h.repo.Update(id, UserIDFromContext(r), vals.Amount, vals.Description, vals.Date, vals.CategoryID); err != nil {
		h.serverError(w, r)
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
		h.notFound(w, r)
		return
	}
	if err := h.repo.Delete(id, UserIDFromContext(r)); err != nil {
		h.serverError(w, r)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// ---------- статистика (этап 6) ----------

func (h *Handler) StatsPageHandler(w http.ResponseWriter, r *http.Request) {
	data := h.baseData(r)
	data["Title"] = "Статистика расходов"
	h.render(w, h.statsTmpl, data)
}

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
		h.serverError(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(stats)
}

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
		h.serverError(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(stats)
}