package handlers

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"math"
	"net/http"
	"net/mail"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"myserver/internal/models"
	"myserver/internal/repository"
)

type Handler struct {
	repo          *repository.ExpenseRepository
	cats          *repository.CategoryRepository
	users         *repository.UserRepository
	sessions      *repository.SessionRepository
	sessionSecret string
	indexTmpl     *template.Template
	addTmpl       *template.Template
	editTmpl      *template.Template
	loginTmpl     *template.Template
	registerTmpl  *template.Template
	statsTmpl     *template.Template
	notFoundTmpl  *template.Template
	errorTmpl     *template.Template
}

func NewHandler(repo *repository.ExpenseRepository, cats *repository.CategoryRepository,
	users *repository.UserRepository, sessions *repository.SessionRepository,
	indexTmpl, addTmpl, editTmpl, loginTmpl, registerTmpl, statsTmpl,
	notFoundTmpl, errorTmpl *template.Template, sessionSecret string) *Handler {
	return &Handler{
		repo: repo, cats: cats, users: users, sessions: sessions,
		sessionSecret: sessionSecret,
		indexTmpl:     indexTmpl, addTmpl: addTmpl, editTmpl: editTmpl,
		loginTmpl: loginTmpl, registerTmpl: registerTmpl, statsTmpl: statsTmpl,
		notFoundTmpl: notFoundTmpl, errorTmpl: errorTmpl,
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

// ---------- cookie + подпись сессии (Этап 8) ----------

// signSession — id + "." + HMAC-SHA256(id, секрет).
func (h *Handler) signSession(id string) string {
	mac := hmac.New(sha256.New, []byte(h.sessionSecret))
	mac.Write([]byte(id))
	return id + "." + hex.EncodeToString(mac.Sum(nil))
}

// verifySession — проверяет подпись и возвращает «голый» id сессии.
func (h *Handler) verifySession(value string) (string, bool) {
	parts := strings.SplitN(value, ".", 2)
	if len(parts) != 2 {
		return "", false
	}
	id, sig := parts[0], parts[1]
	mac := hmac.New(sha256.New, []byte(h.sessionSecret))
	mac.Write([]byte(id))
	expected := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(expected)) {
		return "", false
	}
	return id, true
}

func (h *Handler) setSessionCookie(w http.ResponseWriter, id string) {
	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    h.signSession(id),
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

// RequireAuth — пропускает только авторизованных (с корректной подписью cookie)
func (h *Handler) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("session")
		if err != nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		sessionID, ok := h.verifySession(cookie.Value)
		if !ok {
			clearSessionCookie(w)
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		userID, err := h.sessions.GetUserID(sessionID)
		if err != nil || userID == 0 {
			clearSessionCookie(w)
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		ctx := context.WithValue(r.Context(), userIDKey, userID)
		next(w, r.WithContext(ctx))
	}
}

// Recover — ловит панику: стек в лог + страница 500, сервер не падает.
func (h *Handler) Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("ПАНИКА %s %s: %v\n%s", r.Method, r.URL.RequestURI(), rec, debug.Stack())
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
		http.Error(w, "Ошибка шаблона", http.StatusInternalServerError)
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

func (h *Handler) notFound(w http.ResponseWriter, r *http.Request) {
	data := h.baseData(r)
	data["Title"] = "Страница не найдена"
	w.WriteHeader(http.StatusNotFound)
	h.render(w, h.notFoundTmpl, data)
}

func (h *Handler) serverError(w http.ResponseWriter, r *http.Request) {
	data := h.baseData(r)
	data["Title"] = "Ошибка сервера"
	w.WriteHeader(http.StatusInternalServerError)
	h.render(w, h.errorTmpl, data)
}

// ---------- Этап 7: валидация формы траты ----------

type expenseForm struct {
	ID          string
	Amount      string
	Description string
	Date        string
	CategoryID  string
}

func readExpenseForm(r *http.Request) expenseForm {
	return expenseForm{
		ID:          strings.TrimSpace(r.FormValue("id")),
		Amount:      strings.TrimSpace(r.FormValue("amount")),
		Description: strings.TrimSpace(r.FormValue("description")),
		Date:        strings.TrimSpace(r.FormValue("date")),
		CategoryID:  strings.TrimSpace(r.FormValue("category_id")),
	}
}

func validateExpense(f expenseForm, categories []models.Category) (float64, time.Time, int, []string) {
	var errs []string

	amount, err := strconv.ParseFloat(strings.ReplaceAll(f.Amount, ",", "."), 64)
	if err != nil || math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 {
		errs = append(errs, "Сумма должна быть положительным числом (например 150.50).")
	} else if amount > 1_000_000_000 {
		errs = append(errs, "Сумма слишком большая.")
	}

	if f.Description == "" {
		errs = append(errs, "Описание обязательно.")
	} else if len([]rune(f.Description)) > 200 {
		errs = append(errs, "Описание не должно быть длиннее 200 символов.")
	}

	date, err := time.Parse("2006-01-02", f.Date)
	if err != nil {
		errs = append(errs, "Дата обязательна в формате ГГГГ-ММ-ДД.")
	} else if date.Year() < 2000 || date.Year() > 2100 {
		errs = append(errs, "Дата должна быть в диапазоне 2000–2100 годов.")
	}

	categoryID := 0
	if f.CategoryID != "" {
		var err error
		categoryID, err = strconv.Atoi(f.CategoryID)
		if err != nil || categoryID < 0 {
			errs = append(errs, "Некорректная категория.")
			categoryID = 0
		} else if categoryID > 0 {
			found := false
			for _, c := range categories {
				if c.ID == categoryID {
					found = true
					break
				}
			}
			if !found {
				errs = append(errs, "Выбранная категория не существует.")
			}
		}
	}

	return amount, date, categoryID, errs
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
	h.setSessionCookie(w, sessionID)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// ---------- выход ----------

func (h *Handler) LogoutHandler(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie("session"); err == nil {
		if id, ok := h.verifySession(cookie.Value); ok {
			h.sessions.Delete(id)
		}
	}
	clearSessionCookie(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// ---------- траты (только свои) ----------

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
	categories, err := h.cats.GetAll()
	if err != nil {
		h.serverError(w, r)
		return
	}
	data := h.baseData(r)
	data["Title"] = "Добавить трату"
	data["Categories"] = categories
	data["Form"] = expenseForm{
		Date:       time.Now().Format("2006-01-02"),
		CategoryID: "0",
	}
	h.render(w, h.addTmpl, data)
}

func (h *Handler) AddHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Ошибка формы", http.StatusBadRequest)
		return
	}
	f := readExpenseForm(r)

	categories, err := h.cats.GetAll()
	if err != nil {
		h.serverError(w, r)
		return
	}

	amount, date, categoryID, errs := validateExpense(f, categories)
	if len(errs) > 0 {
		data := h.baseData(r)
		data["Title"] = "Добавить трату"
		data["Categories"] = categories
		data["Form"] = f
		data["Errors"] = errs
		w.WriteHeader(http.StatusBadRequest)
		h.render(w, h.addTmpl, data)
		return
	}

	if err := h.repo.Create(UserIDFromContext(r), amount, f.Description, date, categoryID); err != nil {
		h.serverError(w, r)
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
		h.notFound(w, r)
		return
	}
	categories, err := h.cats.GetAll()
	if err != nil {
		h.serverError(w, r)
		return
	}
	data := h.baseData(r)
	data["Title"] = "Редактировать трату"
	data["Categories"] = categories
	data["Form"] = expenseForm{
		ID:          strconv.Itoa(expense.ID),
		Amount:      strconv.FormatFloat(expense.Amount, 'f', -1, 64),
		Description: expense.Description,
		Date:        expense.Date.Format("2006-01-02"),
		CategoryID:  strconv.Itoa(expense.CategoryID),
	}
	h.render(w, h.editTmpl, data)
}

func (h *Handler) EditHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Ошибка формы", http.StatusBadRequest)
		return
	}
	f := readExpenseForm(r)

	id, err := strconv.Atoi(f.ID)
	if err != nil || id <= 0 {
		http.Error(w, "Неверный id", http.StatusBadRequest)
		return
	}
	if _, err := h.repo.GetByID(id, UserIDFromContext(r)); err != nil {
		h.notFound(w, r)
		return
	}

	categories, err := h.cats.GetAll()
	if err != nil {
		h.serverError(w, r)
		return
	}

	amount, date, categoryID, errs := validateExpense(f, categories)
	if len(errs) > 0 {
		data := h.baseData(r)
		data["Title"] = "Редактировать трату"
		data["Categories"] = categories
		data["Form"] = f
		data["Errors"] = errs
		w.WriteHeader(http.StatusBadRequest)
		h.render(w, h.editTmpl, data)
		return
	}

	if err := h.repo.Update(id, UserIDFromContext(r), amount, f.Description, date, categoryID); err != nil {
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
		http.Error(w, "Неверный id", http.StatusBadRequest)
		return
	}
	if err := h.repo.Delete(id, UserIDFromContext(r)); err != nil {
		h.serverError(w, r)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// ---------- Этап 6: статистика ----------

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

// ---------- Этап 8: экспорт CSV ----------

// ExportHandler — скачивание трат текущего пользователя в CSV.
// Поддерживает те же фильтры, что и список: ?category=&from=&to=
func (h *Handler) ExportHandler(w http.ResponseWriter, r *http.Request) {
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

	filename := fmt.Sprintf("expenses_%s.csv", time.Now().Format("2006-01-02"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.WriteHeader(http.StatusOK)

	// BOM, чтобы Excel корректно открывал кириллицу в UTF-8.
	w.Write([]byte{0xEF, 0xBB, 0xBF})

	cw := csv.NewWriter(w)
	cw.Write([]string{"ID", "Дата", "Сумма", "Описание", "Категория"})
	for _, e := range expenses {
		cw.Write([]string{
			strconv.Itoa(e.ID),
			e.Date.Format("2006-01-02"),
			strconv.FormatFloat(e.Amount, 'f', 2, 64),
			e.Description,
			e.CategoryName,
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		log.Printf("Ошибка записи CSV: %v", err)
	}
}