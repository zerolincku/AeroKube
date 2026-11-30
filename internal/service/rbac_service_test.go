package service

import (
	"errors"
	"strings"
	"testing"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/response"

	"golang.org/x/crypto/bcrypt"
)

func TestRBACValidation(t *testing.T) {
	t.Run("user", func(t *testing.T) {
		input, err := rbacUserInput(model.RBACUserInput{Username: " Example.User "}, true)
		if err != nil || input.Username != "example.user" || input.Enabled == nil || !*input.Enabled {
			t.Fatalf("input=%+v err=%v", input, err)
		}
		for _, username := range []string{"ab", "bad user", "用户", "' OR 1=1 --", strings.Repeat("a", 65)} {
			if _, err := rbacUserInput(model.RBACUserInput{Username: username}, true); err == nil {
				t.Errorf("accepted username %q", username)
			}
		}
		if _, err := rbacUserInput(model.RBACUserInput{Username: "rename"}, false); err == nil {
			t.Fatal("rename accepted")
		}
		if _, err := rbacUserInput(model.RBACUserInput{Password: "bypass"}, false); err == nil {
			t.Fatal("password bypass accepted")
		}
		if _, err := rbacUserInput(model.RBACUserInput{}, false); err == nil {
			t.Fatal("missing enabled accepted")
		}
		if _, err := rbacUserInput(model.RBACUserInput{Username: "valid", DisplayName: "bad\x00name"}, true); err == nil {
			t.Fatal("NUL display name accepted")
		}
	})
	t.Run("entry", func(t *testing.T) {
		if _, err := rbacEntryInput(model.RBACEntryInput{Code: "custom.read", Name: "Custom"}, true); err != nil {
			t.Fatal(err)
		}
		for _, input := range []model.RBACEntryInput{{Code: "a", Name: "name"}, {Code: "UPPER", Name: "name"}, {Code: "good.code", Name: "  "}, {Code: "good.code", Name: strings.Repeat("a", 129)}} {
			if _, err := rbacEntryInput(input, true); err == nil {
				t.Errorf("invalid entry accepted: %+v", input)
			}
		}
		if _, err := rbacEntryInput(model.RBACEntryInput{Code: "good.code", Name: "bad\x00name"}, true); err == nil {
			t.Fatal("NUL entry accepted")
		}
	})
	t.Run("pagination", func(t *testing.T) {
		query, err := rbacQuery(model.RBACQuery{})
		if err != nil || query.Page != 1 || query.PageSize != 20 {
			t.Fatalf("query=%+v err=%v", query, err)
		}
		for _, query := range []model.RBACQuery{{Page: -1}, {Page: 1000001}, {PageSize: 101}, {PageSize: -1}, {Search: strings.Repeat("x", 129)}} {
			if _, err := rbacQuery(query); err == nil {
				t.Errorf("invalid query accepted: %+v", query)
			}
		}
	})
	t.Run("uuid", func(t *testing.T) {
		if err := rbacID("123e4567-e89b-12d3-a456-426614174000"); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"", "1", "123e4567e89b12d3a456426614174000", "zzze4567-e89b-12d3-a456-426614174000"} {
			if rbacID(id) == nil {
				t.Errorf("invalid UUID %q", id)
			}
		}
	})
	t.Run("version", func(t *testing.T) {
		if rbacVersion(1, 1) != nil || rbacVersion(1, 0) == nil || rbacVersion(2, 1) == nil {
			t.Fatal("version guard failed")
		}
	})
}

func TestRBACPasswordHashing(t *testing.T) {
	for _, password := range []string{"", "too-short", strings.Repeat("a", 73), strings.Repeat(" ", 12), strings.Repeat("密", 25)} {
		if _, err := rbacPassword(password); err == nil {
			t.Errorf("accepted invalid password of %d bytes", len(password))
		}
	}
	password := "long-enough-password!"
	hash, err := rbacPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		t.Fatal(err)
	}
	cost, err := bcrypt.Cost([]byte(hash))
	if err != nil || cost != 12 {
		t.Fatalf("cost=%d err=%v", cost, err)
	}
	if cost, err := bcrypt.Cost([]byte(rbacDummyHash)); err != nil || cost != 12 {
		t.Fatalf("dummy cost=%d err=%v", cost, err)
	}
}

func TestRBACErrorMapping(t *testing.T) {
	for _, test := range []struct {
		err    error
		status int
	}{{repository.ErrRBACNotFound, 404}, {repository.ErrRBACConflict, 409}, {repository.ErrRBACUnauthorized, 401}, {repository.ErrRBACThrottled, 429}} {
		var appErr *response.AppError
		if !errors.As(rbacServiceError(test.err), &appErr) || appErr.HTTPStatus != test.status {
			t.Errorf("wrong mapping for %v", test.err)
		}
	}
	internal := errors.New("database unavailable")
	if !errors.Is(rbacServiceError(internal), internal) {
		t.Fatal("internal error lost")
	}
}
