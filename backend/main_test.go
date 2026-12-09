package main

import (
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRetryDatabaseReadAfterClosedStream(t *testing.T) {
	previousDB := db
	testDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db = testDB
	t.Cleanup(func() {
		db = previousDB
		_ = testDB.Close()
	})

	calls := 0
	err = retryDatabaseRead("GET /products", func() error {
		calls++
		if calls == 1 {
			return errors.New("failed to execute sql: stream is closed")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("read attempts = %d, want 2", calls)
	}
}

func TestWriteDatabaseFailureHidesDriverDetails(t *testing.T) {
	response := httptest.NewRecorder()
	writeDatabaseFailure(response, "GET /products", errors.New("stream is closed: private detail"))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
	if strings.Contains(response.Body.String(), "private detail") {
		t.Fatalf("response exposed database error: %q", response.Body.String())
	}
}

func TestIsRetryableDatabaseError(t *testing.T) {
	for _, msg := range []string{
		"failed to execute sql: stream is closed",
		"error code STREAM_EXPIRED: stream expired",
	} {
		if !isRetryableDatabaseError(errors.New(msg)) {
			t.Fatalf("%q should be retryable", msg)
		}
	}
	for _, err := range []error{
		sql.ErrNoRows,
		errors.New("no such table: products"),
	} {
		if isRetryableDatabaseError(err) {
			t.Fatalf("%v should not be retried", err)
		}
	}
}

func TestConfigureDBPoolDisablesIdlePoolingForTurso(t *testing.T) {
	tursoDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer tursoDB.Close()

	configureDBPool(tursoDB, true)
	if stats := tursoDB.Stats(); stats.MaxOpenConnections != 4 {
		t.Fatalf("Turso MaxOpenConnections = %d, want 4", stats.MaxOpenConnections)
	}
	if err := tursoDB.Ping(); err != nil {
		t.Fatal(err)
	}
	if idle := tursoDB.Stats().Idle; idle != 0 {
		t.Fatalf("Turso idle connections after query = %d, want 0", idle)
	}

	localDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer localDB.Close()

	configureDBPool(localDB, false)
	if stats := localDB.Stats(); stats.MaxOpenConnections != 1 {
		t.Fatalf("SQLite MaxOpenConnections = %d, want 1", stats.MaxOpenConnections)
	}
	if err := localDB.Ping(); err != nil {
		t.Fatal(err)
	}
	if idle := localDB.Stats().Idle; idle != 1 {
		t.Fatalf("SQLite idle connections after query = %d, want 1", idle)
	}
}

func TestConfiguredDBPath(t *testing.T) {
	tests := []struct {
		name    string
		render  string
		flyApp  string
		path    string
		want    string
		wantErr bool
	}{
		{name: "local default", want: "shop.db"},
		{name: "configured local path", path: "data/shop.db", want: "data/shop.db"},
		{name: "render requires persistent path", render: "true", wantErr: true},
		{name: "render rejects relative path", render: "true", path: "shop.db", wantErr: true},
		{name: "render rejects path outside disk mount", render: "true", path: "/tmp/shop.db", wantErr: true},
		{name: "render accepts absolute mounted path", render: "true", path: "/var/data/shop.db", want: "/var/data/shop.db"},
		{name: "fly requires persistent path", flyApp: "shopmanager", wantErr: true},
		{name: "fly rejects relative path", flyApp: "shopmanager", path: "shop.db", wantErr: true},
		{name: "fly rejects path outside disk mount", flyApp: "shopmanager", path: "/tmp/shop.db", wantErr: true},
		{name: "fly accepts absolute mounted path", flyApp: "shopmanager", path: "/var/data/shop.db", want: "/var/data/shop.db"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("RENDER", test.render)
			t.Setenv("FLY_APP_NAME", test.flyApp)
			t.Setenv("DB_PATH", test.path)

			got, err := configuredDBPath()
			if (err != nil) != test.wantErr {
				t.Fatalf("configuredDBPath() error = %v, wantErr %v", err, test.wantErr)
			}
			if err == nil && got != test.want {
				t.Fatalf("configuredDBPath() = %q, want %q", got, test.want)
			}
		})
	}
}
