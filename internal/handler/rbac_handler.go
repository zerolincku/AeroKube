package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"unicode/utf8"

	"aero-kube/internal/model"
	"aero-kube/internal/response"

	"github.com/gin-gonic/gin"
)

// RBACService 定义 HTTP 层依赖的业务接口。
type RBACService interface {
	Login(context.Context, model.RBACLogin) (model.RBACSession, error)
	Logout(context.Context, string) error
	Me(context.Context) (model.RBACIdentity, error)
	Password(context.Context, string, model.RBACPasswordInput, bool) error
	Users(context.Context, model.RBACQuery) (model.RBACPage[model.RBACUser], error)
	User(context.Context, string) (model.RBACUser, error)
	UserPermissions(context.Context, string) ([]string, error)
	RevokeUserSessions(context.Context, string, int64) error
	Profile(context.Context, model.RBACProfileInput) (model.RBACUser, error)
	PatchUser(context.Context, string, model.RBACUserPatch) (model.RBACUser, error)
	PatchEntry(context.Context, string, string, model.RBACEntryPatch) (model.RBACEntry, error)
	RoleUsers(context.Context, string, model.RBACQuery) (model.RBACPage[model.RBACUser], error)
	ChangeRoleMembers(context.Context, string, model.RBACMemberInput, bool) error
	LoginState(context.Context, string) (model.RBACLoginState, error)
	UnlockUser(context.Context, string, int64) error
	Sessions(context.Context, string) ([]model.RBACSessionInfo, error)
	RevokeOwnSession(context.Context, string) error
	CreateUser(context.Context, model.RBACUserInput) (model.RBACUser, error)
	UpdateUser(context.Context, string, model.RBACUserInput) (model.RBACUser, error)
	DeleteUser(context.Context, string, int64) error
	Entries(context.Context, string, model.RBACQuery) (model.RBACPage[model.RBACEntry], error)
	Entry(context.Context, string, string) (model.RBACEntry, error)
	SaveEntry(context.Context, string, string, model.RBACEntryInput) (model.RBACEntry, error)
	DeleteEntry(context.Context, string, string, int64) error
	Bindings(context.Context, string, string) ([]model.RBACEntry, error)
	ReplaceBindings(context.Context, string, string, model.RBACBindingInput) error
	Audits(context.Context, model.RBACQuery) (model.RBACPage[model.RBACAudit], error)
}

// RBACHandler 提供账号认证和用户角色权限管理接口。
type RBACHandler struct{ service RBACService }

// NewRBACHandler 创建请求处理器。
func NewRBACHandler(service RBACService) *RBACHandler { return &RBACHandler{service: service} }

type rbacVersionBody struct {
	Version int64 `json:"version"`
}

func rbacJSON[Input any](ctx *gin.Context) (Input, bool) {
	var input Input
	invalid := func() (Input, bool) {
		response.Error(ctx, response.BadRequest("JSON 必须为单个对象，字段不可未知、重复、为 null 或超出大小限制", nil))
		return input, false
	}
	ctx.Request.Body = http.MaxBytesReader(ctx.Writer, ctx.Request.Body, 64<<10)
	rawBody, err := io.ReadAll(ctx.Request.Body)
	if err != nil || !utf8.Valid(rawBody) {
		return invalid()
	}
	dec := json.NewDecoder(bytes.NewReader(rawBody))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return invalid()
	}
	allowed, t := make(map[string]bool), reflect.TypeFor[Input]()
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		allowed[name] = true
	}
	fields := make(map[string]json.RawMessage)
	for dec.More() {
		tok, err := dec.Token()
		name, ok := tok.(string)
		if err != nil || !ok || !allowed[name] {
			return invalid()
		}
		if _, dup := fields[name]; dup {
			return invalid()
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return invalid()
		}
		fields[name] = raw
	}
	if _, err := dec.Token(); err != nil || dec.Decode(new(any)) != io.EOF {
		return invalid()
	}
	if payload, err := json.Marshal(fields); err != nil || json.Unmarshal(payload, &input) != nil {
		return invalid()
	}
	return input, true
}

func rbacResult(ctx *gin.Context, data any, err error) {
	if err != nil {
		var appErr *response.AppError
		if errors.As(err, &appErr) && appErr.HTTPStatus == http.StatusTooManyRequests {
			ctx.Header("Retry-After", "900")
		}
		response.Error(ctx, err)
		return
	}
	response.Success(ctx, data)
}

func rbacGet[Out any](fn func(*gin.Context) (Out, error)) gin.HandlerFunc {
	return func(c *gin.Context) { res, err := fn(c); rbacResult(c, res, err) }
}

func rbacQueryRoute[Out any](fn func(*gin.Context, model.RBACQuery) (Out, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		var q model.RBACQuery
		if bindQuery(c, &q, "查询参数非法") {
			res, err := fn(c, q)
			rbacResult(c, res, err)
		}
	}
}

func rbacJSONRoute[In, Out any](fn func(*gin.Context, In) (Out, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		if in, ok := rbacJSON[In](c); ok {
			res, err := fn(c, in)
			rbacResult(c, res, err)
		}
	}
}

func rbacVersionAction(okKey string, fn func(*gin.Context, int64) error) gin.HandlerFunc {
	return rbacJSONRoute(func(c *gin.Context, in rbacVersionBody) (gin.H, error) { return gin.H{okKey: true}, fn(c, in.Version) })
}

// Register 注册公开登录入口及需要认证的管理接口。
func (h *RBACHandler) Register(api *gin.RouterGroup, auth gin.HandlerFunc) {
	s := h.service
	api.POST("/auth/login", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if in, ok := rbacJSON[model.RBACLogin](c); ok {
			res, err := s.Login(c.Request.Context(), in)
			rbacResult(c, res, err)
		}
	})
	secured := api.Group("", auth)
	secured.PATCH("/auth/profile", rbacJSONRoute(func(c *gin.Context, in model.RBACProfileInput) (model.RBACUser, error) {
		return s.Profile(c.Request.Context(), in)
	}))
	secured.GET("/auth/sessions", rbacGet(func(c *gin.Context) ([]model.RBACSessionInfo, error) { return s.Sessions(c.Request.Context(), "") }))
	secured.DELETE("/auth/sessions", func(c *gin.Context) {
		rbacResult(c, gin.H{"revoked": true}, s.RevokeOwnSession(c.Request.Context(), ""))
	})
	secured.DELETE("/auth/sessions/:session_id", func(c *gin.Context) {
		rbacResult(c, gin.H{"revoked": true}, s.RevokeOwnSession(c.Request.Context(), c.Param("session_id")))
	})
	secured.POST("/auth/logout", func(c *gin.Context) {
		parts := strings.Fields(c.GetHeader("Authorization"))
		if len(parts) < 2 {
			response.Error(c, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "需要 Bearer 身份凭证", nil))
			return
		}
		rbacResult(c, gin.H{"logged_out": true}, s.Logout(c.Request.Context(), parts[1]))
	})
	secured.GET("/auth/me", rbacGet(func(c *gin.Context) (model.RBACIdentity, error) { return s.Me(c.Request.Context()) }))
	secured.PUT("/auth/password", rbacJSONRoute(func(c *gin.Context, in model.RBACPasswordInput) (gin.H, error) {
		return gin.H{"changed": true, "reauthenticate": true}, s.Password(c.Request.Context(), "", in, true)
	}))

	rbac := secured.Group("/rbac")
	u := rbac.Group("/users")
	u.GET("", rbacQueryRoute(func(c *gin.Context, q model.RBACQuery) (model.RBACPage[model.RBACUser], error) {
		return s.Users(c.Request.Context(), q)
	}))
	u.GET("/:id", rbacGet(func(c *gin.Context) (model.RBACUser, error) { return s.User(c.Request.Context(), c.Param("id")) }))
	u.POST("", rbacJSONRoute(func(c *gin.Context, in model.RBACUserInput) (model.RBACUser, error) {
		return s.CreateUser(c.Request.Context(), in)
	}))
	u.PUT("/:id", rbacJSONRoute(func(c *gin.Context, in model.RBACUserInput) (model.RBACUser, error) {
		return s.UpdateUser(c.Request.Context(), c.Param("id"), in)
	}))
	u.PATCH("/:id", rbacJSONRoute(func(c *gin.Context, in model.RBACUserPatch) (model.RBACUser, error) {
		return s.PatchUser(c.Request.Context(), c.Param("id"), in)
	}))
	u.DELETE("/:id", rbacVersionAction("deleted", func(c *gin.Context, v int64) error { return s.DeleteUser(c.Request.Context(), c.Param("id"), v) }))
	u.GET("/:id/login-state", rbacGet(func(c *gin.Context) (model.RBACLoginState, error) {
		return s.LoginState(c.Request.Context(), c.Param("id"))
	}))
	u.POST("/:id/unlock", rbacVersionAction("unlocked", func(c *gin.Context, v int64) error { return s.UnlockUser(c.Request.Context(), c.Param("id"), v) }))
	u.GET("/:id/sessions", rbacGet(func(c *gin.Context) ([]model.RBACSessionInfo, error) {
		return s.Sessions(c.Request.Context(), c.Param("id"))
	}))
	u.DELETE("/:id/sessions", rbacVersionAction("revoked", func(c *gin.Context, v int64) error {
		return s.RevokeUserSessions(c.Request.Context(), c.Param("id"), v)
	}))
	u.GET("/:id/permissions", rbacGet(func(c *gin.Context) ([]string, error) { return s.UserPermissions(c.Request.Context(), c.Param("id")) }))
	u.PUT("/:id/password", rbacJSONRoute(func(c *gin.Context, in model.RBACPasswordInput) (gin.H, error) {
		return gin.H{"changed": true}, s.Password(c.Request.Context(), c.Param("id"), in, false)
	}))

	for _, kind := range []string{"roles", "permissions"} {
		k, g := kind, rbac.Group("/"+kind)
		g.GET("", rbacQueryRoute(func(c *gin.Context, q model.RBACQuery) (model.RBACPage[model.RBACEntry], error) {
			return s.Entries(c.Request.Context(), k, q)
		}))
		g.GET("/:id", rbacGet(func(c *gin.Context) (model.RBACEntry, error) { return s.Entry(c.Request.Context(), k, c.Param("id")) }))
		save := rbacJSONRoute(func(c *gin.Context, in model.RBACEntryInput) (model.RBACEntry, error) {
			return s.SaveEntry(c.Request.Context(), k, c.Param("id"), in)
		})
		g.POST("", save)
		g.PUT("/:id", save)
		g.PATCH("/:id", rbacJSONRoute(func(c *gin.Context, in model.RBACEntryPatch) (model.RBACEntry, error) {
			return s.PatchEntry(c.Request.Context(), k, c.Param("id"), in)
		}))
		g.DELETE("/:id", rbacVersionAction("deleted", func(c *gin.Context, v int64) error { return s.DeleteEntry(c.Request.Context(), k, c.Param("id"), v) }))
		if k == "roles" {
			g.GET("/:id/users", rbacQueryRoute(func(c *gin.Context, q model.RBACQuery) (model.RBACPage[model.RBACUser], error) {
				return s.RoleUsers(c.Request.Context(), c.Param("id"), q)
			}))
		}
	}
	for _, pair := range [][2]string{{"users", "roles"}, {"roles", "permissions"}} {
		k, path := pair[0], "/"+pair[0]+"/:id/"+pair[1]
		rbac.GET(path, rbacGet(func(c *gin.Context) ([]model.RBACEntry, error) {
			return s.Bindings(c.Request.Context(), k, c.Param("id"))
		}))
		rbac.PUT(path, rbacJSONRoute(func(c *gin.Context, in model.RBACBindingInput) (gin.H, error) {
			return gin.H{"updated": true, "version": in.Version + 1}, s.ReplaceBindings(c.Request.Context(), k, c.Param("id"), in)
		}))
	}
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		rbac.Handle(method, "/roles/:id/users", rbacJSONRoute(func(c *gin.Context, in model.RBACMemberInput) (gin.H, error) {
			return gin.H{"updated": true}, s.ChangeRoleMembers(c.Request.Context(), c.Param("id"), in, c.Request.Method == http.MethodPost)
		}))
	}
	rbac.GET("/audit-logs", rbacQueryRoute(func(c *gin.Context, q model.RBACQuery) (model.RBACPage[model.RBACAudit], error) {
		return s.Audits(c.Request.Context(), q)
	}))
}
