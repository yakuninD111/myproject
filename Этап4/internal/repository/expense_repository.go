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

// общий SELECT с JOIN; COALESCE подставляет значения для старых строк без категории
const expenseSelect = `
	SELECT e.id, e.amount, e.description, e.date,
	       COALESCE(e.category_id, 0),
	       COALESCE(c.name, 'Без категории')
	FROM expenses e
	LEFT JOIN categories c ON c.id = e.category_id`

// Create — INSERT (categoryID = 0 → NULL)
func (r *ExpenseRepository) Create(amount float64, description string, date time.Time, categoryID int) error {
	var cat interface{}
	if categoryID > 0 {
		cat = categoryID
	}
	_, err := r.db.Exec(
		"INSERT INTO expenses (amount, description, date, category_id) VALUES (?, ?, ?, ?)",
		amount, description, date.Format("2006-01-02"), cat,
	)
	return err
}

// GetFiltered — SELECT с динамическими условиями
func (r *ExpenseRepository) GetFiltered(categoryID int, from, to string) ([]models.Expense, error) {
	query := expenseSelect
	var conditions []string
	var args []interface{}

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
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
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

// GetByID — одна запись с категорией
func (r *ExpenseRepository) GetByID(id int) (models.Expense, error) {
	var e models.Expense
	var dateStr string
	err := r.db.QueryRow(expenseSelect+" WHERE e.id = ?", id).
		Scan(&e.ID, &e.Amount, &e.Description, &dateStr, &e.CategoryID, &e.CategoryName)
	if err != nil {
		return e, err
	}
	e.Date, err = time.Parse("2006-01-02", dateStr)
	return e, err
}

// Update — UPDATE
func (r *ExpenseRepository) Update(id int, amount float64, description string, date time.Time, categoryID int) error {
	var cat interface{}
	if categoryID > 0 {
		cat = categoryID
	}
	_, err := r.db.Exec(
		"UPDATE expenses SET amount = ?, description = ?, date = ?, category_id = ? WHERE id = ?",
		amount, description, date.Format("2006-01-02"), cat, id,
	)
	return err
}

// Delete — DELETE
func (r *ExpenseRepository) Delete(id int) error {
	_, err := r.db.Exec("DELETE FROM expenses WHERE id = ?", id)
	return err
}