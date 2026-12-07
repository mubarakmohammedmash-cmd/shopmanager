package main

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"log"
	"strings"
	"time"
)

func retryDatabaseRead(endpoint string, operation func() error) error {
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		err = operation()
		if err == nil || attempt == 3 || !isRetryableDatabaseError(err) {
			return err
		}
		log.Printf("retrying database read (%s) after transient error (attempt %d): %v", endpoint, attempt, err)
		time.Sleep(time.Duration(attempt) * 100 * time.Millisecond)
	}
	return err
}

func isRetryableDatabaseError(err error) bool {
	if err == nil || errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	message := strings.ToLower(err.Error())
	for _, marker := range []string{
		"stream is closed",
		"stream_expired",
		"connection is closed",
		"use of closed network connection",
		"connection reset by peer",
		"broken pipe",
		"unexpected eof",
	} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

// lookupSession retries transient database errors (e.g. a dropped Turso
// connection) instead of treating them as "not logged in".
func lookupSession(hash string) (authUser, error) {
	var u authUser
	var err error
	for i := 0; i < 3; i++ {
		err = db.QueryRow(`SELECT u.id, u.username, u.role, st.name, u.store_id
			FROM sessions s JOIN users u ON u.id = s.user_id
			JOIN stores st ON st.id = u.store_id
			WHERE s.token_hash = ? AND s.expires_at > datetime('now') AND u.active = 1`,
			hash).Scan(&u.ID, &u.Username, &u.Role, &u.StoreName, &u.StoreID)
		if err == nil || errors.Is(err, sql.ErrNoRows) {
			return u, err
		}
		log.Printf("session lookup retry %d: %v", i+1, err)
		time.Sleep(time.Duration(i+1) * 200 * time.Millisecond)
	}
	return u, err
}
