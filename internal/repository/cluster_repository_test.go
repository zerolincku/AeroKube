package repository

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestMapClusterErr(t *testing.T) {
	t.Parallel()

	unknown := errors.New("connection lost")
	cases := []struct {
		name string
		err  error
		want error
	}{
		{name: "nil"},
		{name: "no rows", err: sql.ErrNoRows, want: ErrClusterNotFound},
		{name: "pg unique violation", err: &pgconn.PgError{Code: "23505"}, want: ErrClusterConflict},
		{name: "sqlite unique violation", err: fakeSQLiteErr(2067), want: ErrClusterConflict},
		{name: "sqlite fk violation", err: fakeSQLiteErr(787), want: ErrClusterConflict},
		{name: "pg check violation", err: fmt.Errorf("insert: %w", &pgconn.PgError{Code: "23514", Message: "clusters_code_check"}), want: ErrClusterInvalid},
		{name: "sqlite check violation", err: fakeSQLiteErr(275), want: ErrClusterInvalid},
		{name: "sqlite not null violation", err: fakeSQLiteErr(1299), want: ErrClusterInvalid},
		{name: "invalid text representation", err: &pgconn.PgError{Code: "22P02", Message: "invalid input syntax for type uuid"}, want: ErrClusterInvalid},
		{name: "string data right truncation", err: &pgconn.PgError{Code: "22001", Message: "value too long"}, want: ErrClusterInvalid},
		{name: "unknown unchanged", err: unknown, want: unknown},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := mapClusterErr(tc.err)
			if tc.want == nil {
				if got != nil {
					t.Fatalf("expected nil, got %v", got)
				}
				return
			}
			if !errors.Is(got, tc.want) {
				t.Fatalf("mapClusterErr(%v) = %v, want errors.Is(_, %v)", tc.err, got, tc.want)
			}
		})
	}
}
