package repository

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

type fakeSQLiteErr int

func (e fakeSQLiteErr) Error() string { return fmt.Sprintf("sqlite error %d", int(e)) }
func (e fakeSQLiteErr) Code() int     { return int(e) }

func TestRBACError(t *testing.T) {
	t.Parallel()

	unknown := errors.New("database unavailable")
	checkViolation := &pgconn.PgError{Code: "23514"}
	wrappedUnknown := fmt.Errorf("query: %w", unknown)
	cases := []struct {
		name string
		err  error
		want error
	}{
		{name: "nil"},
		{name: "not found", err: sql.ErrNoRows, want: ErrRBACNotFound},
		{name: "wrapped not found", err: fmt.Errorf("query: %w", sql.ErrNoRows), want: ErrRBACNotFound},
		{name: "assigned role restrict", err: &pgconn.PgError{Code: "23001", TableName: "rbac_user_roles"}, want: ErrRBACConflict},
		{name: "assigned permission restrict", err: &pgconn.PgError{Code: "23001", TableName: "rbac_role_permissions"}, want: ErrRBACConflict},
		{name: "wrapped restrict", err: fmt.Errorf("delete: %w", &pgconn.PgError{Code: "23001"}), want: ErrRBACConflict},
		{name: "pg unique violation", err: &pgconn.PgError{Code: "23505"}, want: ErrRBACConflict},
		{name: "pg foreign key violation", err: &pgconn.PgError{Code: "23503"}, want: ErrRBACConflict},
		{name: "sqlite unique violation", err: fakeSQLiteErr(2067), want: ErrRBACConflict},
		{name: "sqlite primary key violation", err: fakeSQLiteErr(1555), want: ErrRBACConflict},
		{name: "sqlite fk violation", err: fakeSQLiteErr(787), want: ErrRBACConflict},
		{name: "check violation unchanged", err: checkViolation, want: checkViolation},
		{name: "unknown unchanged", err: unknown, want: unknown},
		{name: "wrapped unknown unchanged", err: wrappedUnknown, want: wrappedUnknown},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			if got := rbacError(testCase.err); !errors.Is(got, testCase.want) {
				t.Fatalf("rbacError(%v) = %v, want %v", testCase.err, got, testCase.want)
			}
		})
	}
}
