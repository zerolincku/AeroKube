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
	decoder := json.NewDecoder(bytes.NewReader(rawBody))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return invalid()
	}
	allowed := make(map[string]bool)
	inputType := reflect.TypeFor[Input]()
	for index := 0; index < inputType.NumField(); index++ {
		name, _, _ := strings.Cut(inputType.Field(index).Tag.Get("json"), ",")
		allowed[name] = true
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return invalid()
		}
		name, ok := token.(string)
		if !ok || !allowed[name] {
			return invalid()
		}
		if _, exists := fields[name]; exists {
			return invalid()
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return invalid()
		}
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return invalid()
		}
		fields[name] = raw
	}
	if _, err := decoder.Token(); err != nil {
		return invalid()
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return invalid()
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return invalid()
	}
	if err := json.Unmarshal(payload, &input); err != nil {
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

func rbacListQuery(ctx *gin.Context) (model.RBACQuery, bool) {
	var query model.RBACQuery
	if err := ctx.ShouldBindQuery(&query); err != nil {
		response.Error(ctx, response.BadRequest("查询参数非法", nil))
		return query, false
	}
	return query, true
}

// Register 注册公开登录入口及需要认证的管理接口。
func (handler *RBACHandler) Register(api *gin.RouterGroup, auth gin.HandlerFunc) {
	api.POST("/auth/login", func(ctx *gin.Context) {
		ctx.Header("Cache-Control", "no-store")
		input, ok := rbacJSON[model.RBACLogin](ctx)
		if !ok {
			return
		}
		result, err := handler.service.Login(ctx.Request.Context(), input)
		rbacResult(ctx, result, err)
	})
	secured := api.Group("", auth)
	handler.registerSelfService(secured)
	secured.POST("/auth/logout", func(ctx *gin.Context) {
		parts := strings.Fields(ctx.GetHeader("Authorization"))
		if len(parts) < 2 {
			response.Error(ctx, response.New(http.StatusUnauthorized, "UNAUTHORIZED", "需要 Bearer 身份凭证", nil))
			return
		}
		rbacResult(ctx, gin.H{"logged_out": true}, handler.service.Logout(ctx.Request.Context(), parts[1]))
	})
	secured.GET("/auth/me", func(ctx *gin.Context) {
		result, err := handler.service.Me(ctx.Request.Context())
		rbacResult(ctx, result, err)
	})
	secured.PUT("/auth/password", func(ctx *gin.Context) {
		input, ok := rbacJSON[model.RBACPasswordInput](ctx)
		if !ok {
			return
		}
		rbacResult(ctx, gin.H{"changed": true, "reauthenticate": true}, handler.service.Password(ctx.Request.Context(), "", input, true))
	})
	rbac := secured.Group("/rbac")
	handler.registerUsers(rbac)
	for _, kind := range []string{"roles", "permissions"} {
		handler.registerEntries(rbac, kind)
	}
	handler.registerBindings(rbac, "users", "roles")
	handler.registerBindings(rbac, "roles", "permissions")
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		rbac.Handle(method, "/roles/:id/users", func(ctx *gin.Context) {
			input, ok := rbacJSON[model.RBACMemberInput](ctx)
			if !ok {
				return
			}
			err := handler.service.ChangeRoleMembers(
				ctx.Request.Context(), ctx.Param("id"), input, ctx.Request.Method == http.MethodPost,
			)
			rbacResult(ctx, gin.H{"updated": true}, err)
		})
	}
	rbac.GET("/audit-logs", func(ctx *gin.Context) {
		query, ok := rbacListQuery(ctx)
		if !ok {
			return
		}
		result, err := handler.service.Audits(ctx.Request.Context(), query)
		rbacResult(ctx, result, err)
	})
}

func (handler *RBACHandler) registerUsers(rbac *gin.RouterGroup) {
	group := rbac.Group("/users")
	group.PATCH("/:id", func(ctx *gin.Context) {
		input, ok := rbacJSON[model.RBACUserPatch](ctx)
		if !ok {
			return
		}
		result, err := handler.service.PatchUser(ctx.Request.Context(), ctx.Param("id"), input)
		rbacResult(ctx, result, err)
	})
	group.GET("/:id/login-state", func(ctx *gin.Context) {
		result, err := handler.service.LoginState(ctx.Request.Context(), ctx.Param("id"))
		rbacResult(ctx, result, err)
	})
	group.POST("/:id/unlock", func(ctx *gin.Context) {
		input, ok := rbacJSON[struct {
			Version int64 `json:"version"`
		}](ctx)
		if !ok {
			return
		}
		rbacResult(ctx, gin.H{"unlocked": true}, handler.service.UnlockUser(ctx.Request.Context(), ctx.Param("id"), input.Version))
	})
	group.GET("/:id/sessions", func(ctx *gin.Context) {
		result, err := handler.service.Sessions(ctx.Request.Context(), ctx.Param("id"))
		rbacResult(ctx, result, err)
	})
	group.GET("/:id/permissions", func(ctx *gin.Context) {
		result, err := handler.service.UserPermissions(ctx.Request.Context(), ctx.Param("id"))
		rbacResult(ctx, result, err)
	})
	group.DELETE("/:id/sessions", func(ctx *gin.Context) {
		input, ok := rbacJSON[struct {
			Version int64 `json:"version"`
		}](ctx)
		if !ok {
			return
		}
		rbacResult(ctx, gin.H{"revoked": true}, handler.service.RevokeUserSessions(ctx.Request.Context(), ctx.Param("id"), input.Version))
	})
	group.GET("", func(ctx *gin.Context) {
		query, ok := rbacListQuery(ctx)
		if !ok {
			return
		}
		result, err := handler.service.Users(ctx.Request.Context(), query)
		rbacResult(ctx, result, err)
	})
	group.GET("/:id", func(ctx *gin.Context) {
		result, err := handler.service.User(ctx.Request.Context(), ctx.Param("id"))
		rbacResult(ctx, result, err)
	})
	group.POST("", func(ctx *gin.Context) {
		input, ok := rbacJSON[model.RBACUserInput](ctx)
		if !ok {
			return
		}
		result, err := handler.service.CreateUser(ctx.Request.Context(), input)
		rbacResult(ctx, result, err)
	})
	group.PUT("/:id", func(ctx *gin.Context) {
		input, ok := rbacJSON[model.RBACUserInput](ctx)
		if !ok {
			return
		}
		result, err := handler.service.UpdateUser(ctx.Request.Context(), ctx.Param("id"), input)
		rbacResult(ctx, result, err)
	})
	group.DELETE("/:id", func(ctx *gin.Context) {
		input, ok := rbacJSON[struct {
			Version int64 `json:"version"`
		}](ctx)
		if !ok {
			return
		}
		rbacResult(ctx, gin.H{"deleted": true}, handler.service.DeleteUser(ctx.Request.Context(), ctx.Param("id"), input.Version))
	})
	group.PUT("/:id/password", func(ctx *gin.Context) {
		input, ok := rbacJSON[model.RBACPasswordInput](ctx)
		if !ok {
			return
		}
		rbacResult(ctx, gin.H{"changed": true}, handler.service.Password(ctx.Request.Context(), ctx.Param("id"), input, false))
	})
}

func (handler *RBACHandler) registerEntries(rbac *gin.RouterGroup, kind string) {
	group := rbac.Group("/" + kind)
	group.PATCH("/:id", func(ctx *gin.Context) {
		input, ok := rbacJSON[model.RBACEntryPatch](ctx)
		if !ok {
			return
		}
		result, err := handler.service.PatchEntry(ctx.Request.Context(), kind, ctx.Param("id"), input)
		rbacResult(ctx, result, err)
	})
	if kind == "roles" {
		group.GET("/:id/users", func(ctx *gin.Context) {
			query, ok := rbacListQuery(ctx)
			if !ok {
				return
			}
			result, err := handler.service.RoleUsers(ctx.Request.Context(), ctx.Param("id"), query)
			rbacResult(ctx, result, err)
		})
	}
	group.GET("", func(ctx *gin.Context) {
		query, ok := rbacListQuery(ctx)
		if !ok {
			return
		}
		result, err := handler.service.Entries(ctx.Request.Context(), kind, query)
		rbacResult(ctx, result, err)
	})
	group.GET("/:id", func(ctx *gin.Context) {
		result, err := handler.service.Entry(ctx.Request.Context(), kind, ctx.Param("id"))
		rbacResult(ctx, result, err)
	})
	save := func(ctx *gin.Context) {
		input, ok := rbacJSON[model.RBACEntryInput](ctx)
		if !ok {
			return
		}
		result, err := handler.service.SaveEntry(ctx.Request.Context(), kind, ctx.Param("id"), input)
		rbacResult(ctx, result, err)
	}
	group.POST("", save)
	group.PUT("/:id", save)
	group.DELETE("/:id", func(ctx *gin.Context) {
		input, ok := rbacJSON[struct {
			Version int64 `json:"version"`
		}](ctx)
		if !ok {
			return
		}
		rbacResult(ctx, gin.H{"deleted": true}, handler.service.DeleteEntry(ctx.Request.Context(), kind, ctx.Param("id"), input.Version))
	})
}

func (handler *RBACHandler) registerSelfService(secured *gin.RouterGroup) {
	secured.PATCH("/auth/profile", func(ctx *gin.Context) {
		input, ok := rbacJSON[model.RBACProfileInput](ctx)
		if !ok {
			return
		}
		result, err := handler.service.Profile(ctx.Request.Context(), input)
		rbacResult(ctx, result, err)
	})
	secured.GET("/auth/sessions", func(ctx *gin.Context) {
		result, err := handler.service.Sessions(ctx.Request.Context(), "")
		rbacResult(ctx, result, err)
	})
	secured.DELETE("/auth/sessions", func(ctx *gin.Context) {
		rbacResult(ctx, gin.H{"revoked": true}, handler.service.RevokeOwnSession(ctx.Request.Context(), ""))
	})
	secured.DELETE("/auth/sessions/:session_id", func(ctx *gin.Context) {
		rbacResult(ctx, gin.H{"revoked": true}, handler.service.RevokeOwnSession(ctx.Request.Context(), ctx.Param("session_id")))
	})
}

func (handler *RBACHandler) registerBindings(rbac *gin.RouterGroup, kind, target string) {
	path := "/" + kind + "/:id/" + target
	rbac.GET(path, func(ctx *gin.Context) {
		result, err := handler.service.Bindings(ctx.Request.Context(), kind, ctx.Param("id"))
		rbacResult(ctx, result, err)
	})
	rbac.PUT(path, func(ctx *gin.Context) {
		input, ok := rbacJSON[model.RBACBindingInput](ctx)
		if !ok {
			return
		}
		rbacResult(ctx, gin.H{"updated": true, "version": input.Version + 1}, handler.service.ReplaceBindings(ctx.Request.Context(), kind, ctx.Param("id"), input))
	})
}
