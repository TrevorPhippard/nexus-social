package dbinit

import (
	"testing"
	"testing/fstest"
)

func TestMaintenanceDSN(t *testing.T) {
	maint, db, err := maintenanceDSN("postgres://nexus:nexus@postgres:5432/auth_db?sslmode=disable")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if db != "auth_db" {
		t.Fatalf("expected auth_db, got %q", db)
	}
	if maint != "postgres://nexus:nexus@postgres:5432/postgres?sslmode=disable" {
		t.Fatalf("unexpected maintenance dsn: %q", maint)
	}
}

func TestSortedSQLFiles(t *testing.T) {
	fsys := fstest.MapFS{
		"migrations/002_outbox.sql": {Data: []byte("SELECT 2;")},
		"migrations/001_init.sql":   {Data: []byte("SELECT 1;")},
		"migrations/README.md":      {Data: []byte("ignore")},
	}
	files, err := sortedSQLFiles(fsys, "migrations")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(files) != 2 || files[0] != "migrations/001_init.sql" || files[1] != "migrations/002_outbox.sql" {
		t.Fatalf("unexpected sorted files: %v", files)
	}
}
