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