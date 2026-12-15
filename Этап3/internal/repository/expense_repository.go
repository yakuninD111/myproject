package repository

import (
	"database/sql"
	"time"

	"myserver/internal/models"
)

// ExpenseRepository инкапсулирует весь SQL для трат
type ExpenseRepository struct {
	db *sql.DB
}

func NewExpenseRepository(db *sql.DB) *ExpenseRepository {
	return &ExpenseRepository{db: db}
}

// Create — INSERT
func (r *ExpenseRepository) Create(amount float64, description string, date time.Time) error {
	_, err := r.db.Exec(
		"INSERT INTO expenses (amount, description, date) VALUES (?, ?, ?)",
		amount, description, date.Format("2006-01-02"),
	)
	return err
}

// GetAll — SELECT всех записей
func (r *ExpenseRepository) GetAll() ([]models.Expense, error) {
	rows, err := r.db.Query("SELECT id, amount, description, date FROM expenses ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close() // обязательно освобождаем соединение

	var expenses []models.Expense
	for rows.Next() {
		var e models.Expense
		var dateStr string

		err := rows.Scan(&e.ID, &e.Amount, &e.Description, &dateStr)
		if err != nil {
			return nil, err
		}

		e.Date, err = time.Parse("2006-01-02", dateStr)
		if err != nil {
			return nil, err
		}
		expenses = append(expenses, e)
	}
	return expenses, rows.Err() // проверяем ошибки, возникшие при переборе
}

// GetByID — SELECT одной записи
func (r *ExpenseRepository) GetByID(id int) (models.Expense, error) {
	var e models.Expense
	var dateStr string

	err := r.db.QueryRow(
		"SELECT id, amount, description, date FROM expenses WHERE id = ?", id,
	).Scan(&e.ID, &e.Amount, &e.Description, &dateStr)
	if err != nil {
		return e, err // если записи нет — вернётся sql.ErrNoRows
	}

	e.Date, err = time.Parse("2006-01-02", dateStr)
	return e, err
}

// Update — UPDATE
func (r *ExpenseRepository) Update(id int, amount float64, description string, date time.Time) error {
	_, err := r.db.Exec(
		"UPDATE expenses SET amount = ?, description = ?, date = ? WHERE id = ?",
		amount, description, date.Format("2006-01-02"), id,
	)
	return err
}

// Delete — DELETE
func (r *ExpenseRepository) Delete(id int) error {
	_, err := r.db.Exec("DELETE FROM expenses WHERE id = ?", id)
	return err
}