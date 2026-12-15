package repository

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"time"
)

type SessionRepository struct {
	db *sql.DB
}

func NewSessionRepository(db *sql.DB) *SessionRepository {
	return &SessionRepository{db: db}
}

const sessionTTL = 7 * 24 * time.Hour

// Create — создаёт сессию и возвращает её случайный id
func (r *SessionRepository) Create(userID int) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	id := hex.EncodeToString(b)

	expires := time.Now().Add(sessionTTL).Format(time.RFC3339)
	_, err := r.db.Exec(
		"INSERT INTO sessions (session_id, user_id, expires_at) VALUES (?, ?, ?)",
		id, userID, expires,
	)
	return id, err
}

// GetUserID — возвращает владельца живой сессии (0/ошибка если нет или истекла)
func (r *SessionRepository) GetUserID(sessionID string) (int, error) {
	var userID int
	var expiresStr string
	err := r.db.QueryRow(
		"SELECT user_id, expires_at FROM sessions WHERE session_id = ?", sessionID,
	).Scan(&userID, &expiresStr)
	if err != nil {
		return 0, err
	}

	expires, err := time.Parse(time.RFC3339, expiresStr)
	if err != nil {
		return 0, err
	}
	if time.Now().After(expires) {
		r.db.Exec("DELETE FROM sessions WHERE session_id = ?", sessionID)
		return 0, sql.ErrNoRows
	}
	return userID, nil
}

// Delete — инвалидация сессии (выход)
func (r *SessionRepository) Delete(sessionID string) error {
	_, err := r.db.Exec("DELETE FROM sessions WHERE session_id = ?", sessionID)
	return err
}