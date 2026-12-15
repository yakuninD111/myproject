package repository

import (
	"database/sql"
	"strings"
	"time"

	"myserver/internal/models"
)

type ExpenseRepository struct {
	db *sql.DB
}

func NewExpenseRepository(db *sql.DB) *ExpenseRepository {
	return &ExpenseRepository{db: db}
}

const expenseSelect = `
	SELECT e.id, e.amount, e.description, e.date,
	       COALESCE(e.category_id, 0),
	       COALESCE(c.name, 'Без категории')
	FROM expenses e
	LEFT JOIN categories c ON c.id = e.category_id`

func (r *ExpenseRepository) Create(userID int, amount float64, description string, date time.Time, categoryID int) error {
	var cat interface{}
	if categoryID > 0 {
		cat = categoryID
	}
	_, err := r.db.Exec(
		"INSERT INTO expenses (user_id, amount, description, date, category_id) VALUES (?, ?, ?, ?, ?)",
		userID, amount, description, date.Format("2006-01-02"), cat,
	)
	return err
}

// GetFiltered — список ТОЛЬКО своих трат + фильтры этапа 4
func (r *ExpenseRepository) GetFiltered(userID, categoryID int, from, to string) ([]models.Expense, error) {
	query := expenseSelect
	conditions := []string{"e.user_id = ?"}
	args := []interface{}{userID}

	if categoryID > 0 {
		conditions = append(conditions, "e.category_id = ?")
		args = append(args, categoryID)
	}
	if from != "" {
		conditions = append(conditions, "e.date >= ?")
		args = append(args, from)
	}
	if to != "" {
		conditions = append(conditions, "e.date <= ?")
		args = append(args, to)
	}
	query += " WHERE " + strings.Join(conditions, " AND ")
	query += " ORDER BY e.date DESC, e.id DESC"

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var expenses []models.Expense
	for rows.Next() {
		var e models.Expense
		var dateStr string
		if err := rows.Scan(&e.ID, &e.Amount, &e.Description, &dateStr, &e.CategoryID, &e.CategoryName); err != nil {
			return nil, err
		}
		e.Date, err = time.Parse("2006-01-02", dateStr)
		if err != nil {
			return nil, err
		}
		expenses = append(expenses, e)
	}
	return expenses, rows.Err()
}

// GetByID — чужая трата не найдётся (id + user_id)
func (r *ExpenseRepository) GetByID(id, userID int) (models.Expense, error) {
	var e models.Expense
	var dateStr string
	err := r.db.QueryRow(expenseSelect+" WHERE e.id = ? AND e.user_id = ?", id, userID).
		Scan(&e.ID, &e.Amount, &e.Description, &dateStr, &e.CategoryID, &e.CategoryName)
	if err != nil {
		return e, err
	}
	e.Date, err = time.Parse("2006-01-02", dateStr)
	return e, err
}

func (r *ExpenseRepository) Update(id, userID int, amount float64, description string, date time.Time, categoryID int) error {
	var cat interface{}
	if categoryID > 0 {
		cat = categoryID
	}
	_, err := r.db.Exec(
		"UPDATE expenses SET amount = ?, description = ?, date = ?, category_id = ? WHERE id = ? AND user_id = ?",
		amount, description, date.Format("2006-01-02"), cat, id, userID,
	)
	return err
}

func (r *ExpenseRepository) Delete(id, userID int) error {
	_, err := r.db.Exec("DELETE FROM expenses WHERE id = ? AND user_id = ?", id, userID)
	return err
}

// ---------- Этап 6: статистика (только свои траты) ----------

// GetStatsByCategory — сумма трат по категориям за период [from, to].
// Пустые from/to означают «без ограничения».
func (r *ExpenseRepository) GetStatsByCategory(userID int, from, to string) ([]models.CategoryStat, error) {
	conditions := []string{"e.user_id = ?"}
	args := []interface{}{userID}
	if from != "" {
		conditions = append(conditions, "e.date >= ?")
		args = append(args, from)
	}
	if to != "" {
		conditions = append(conditions, "e.date <= ?")
		args = append(args, to)
	}

	query := `
		SELECT COALESCE(c.name, 'Без категории'), SUM(e.amount)
		FROM expenses e
		LEFT JOIN categories c ON c.id = e.category_id
		WHERE ` + strings.Join(conditions, " AND ") + `
		GROUP BY e.category_id
		ORDER BY SUM(e.amount) DESC`

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// make(..., 0) гарантирует, что даже при отсутствии данных
	// в JSON уйдёт [] , а не null (иначе JS data.map сломается).
	stats := make([]models.CategoryStat, 0)
	for rows.Next() {
		var s models.CategoryStat
		if err := rows.Scan(&s.CategoryName, &s.TotalAmount); err != nil {
			return nil, err
		}
		stats = append(stats, s)
	}
	return stats, rows.Err()
}

// GetStatsByMonth — сумма трат по месяцам. year="" — все годы, иначе только указанный.
func (r *ExpenseRepository) GetStatsByMonth(userID int, year string) ([]models.MonthStat, error) {
	query := `
		SELECT strftime('%Y-%m', date), SUM(amount)
		FROM expenses
		WHERE user_id = ?`
	args := []interface{}{userID}
	if year != "" {
		query += ` AND strftime('%Y', date) = ?`
		args = append(args, year)
	}
	query += `
		GROUP BY strftime('%Y-%m', date)
		ORDER BY strftime('%Y-%m', date) ASC`

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	stats := make([]models.MonthStat, 0)
	for rows.Next() {
		var s models.MonthStat
		if err := rows.Scan(&s.Month, &s.TotalAmount); err != nil {
			return nil, err
		}
		stats = append(stats, s)
	}
	return stats, rows.Err()
}