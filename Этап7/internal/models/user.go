package models

// User — пользователь приложения
type User struct {
	ID           int
	Email        string
	PasswordHash string
}